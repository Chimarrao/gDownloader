// Package main é o processo do backend Go: sobe a porta de entrada e o motor.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	"github.com/rs/cors"

	front "gdownloader-go/internal"
	"gdownloader-go/internal/archive/passwords"
	"gdownloader-go/internal/captcha"
	"gdownloader-go/internal/db"
	"gdownloader-go/internal/db/history"
	"gdownloader-go/internal/db/migrations"
	"gdownloader-go/internal/engine/packages"
	"gdownloader-go/internal/engine/stats"
	"gdownloader-go/internal/helpers/applog"
	"gdownloader-go/internal/helpers/hashverify"
	"gdownloader-go/internal/helpers/health"
	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers"
	"gdownloader-go/internal/providers/sites/engines/onedriveengine"
	"gdownloader-go/internal/providers/sites/engines/pcloudengine"
	"gdownloader-go/internal/providers/torrent/torrentapi"
	"gdownloader-go/internal/providers/torrent/torrentengine"
	"gdownloader-go/internal/tools/capturestate"
	"gdownloader-go/internal/tools/clicknload"
	"gdownloader-go/internal/tools/config"
	"gdownloader-go/internal/tools/integrity"
	"gdownloader-go/internal/tools/links"
	"gdownloader-go/internal/tools/proxyintercept"
	"gdownloader-go/internal/tools/reconnect"
	"gdownloader-go/internal/tools/system"
	"gdownloader-go/internal/tools/ws"
)

// main (354 linhas) implementa main (354 linhas) no pacote main, conforme o contrato de main.go.
func main() {
	if len(os.Args) < 2 {
		log.Fatalf("uso: %s <caminho-do-banco>", os.Args[0])
	}
	dbPath := os.Args[1]
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		log.Fatalf("criar a pasta do banco: %v", err)
	}

	exitWithParent()

	// O log vai também para logs/app.log.AAAA-MM-DD (a tela de diagnóstico do app lê esses arquivos).
	defer applog.Setup(dbPath)()

	database, err := db.Open(dbPath)
	if err != nil {
		log.Fatalf("falha ao abrir DB %s: %v", dbPath, err)
	}
	defer database.Close()

	// Roda migrações idempotentes (mesmas 22 do Rust) — permite Rust+Go compartilharem o arquivo
	if err := migrations.Run(database); err != nil {
		log.Fatalf("falha nas migrações: %v", err)
	}
	log.Printf("Go: migrações ok, DB=%s", dbPath)

	// Checkpoint periódico do WAL — portado de lib.rs:85 (a cada 2 min trunca WAL para não inflar)
	go func() {
		ticker := time.NewTicker(120 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			db.CheckpointWAL(database)
		}
	}()

	// Proxy intercept manager — portado de proxy_intercept.rs spawn_intercept_proxy_manager
	proxyintercept.SpawnInterceptProxyManager(database, dbPath)

	// Torrents — feature exclusiva do Go (anacrolix/torrent), sem depender de
	// nenhum cliente de torrent externo. Ver internal/providers/torrent/torrentengine.
	torrentEngine := torrentengine.NewEngine(database)
	// O controle dos pedaços baixados fica numa pasta do app, não na pasta de downloads.
	torrentEngine.SetPieceCompletionDir(filepath.Join(filepath.Dir(dbPath), "torrent"))
	torrentEngine.LoadPersisted()
	config.SetTorrentEngine(torrentEngine)

	// Motores de download que rodam de verdade no Go (rede->disco, com
	// retomada) — início da migração gradual dos provedores pro Go. Listener
	// próprio em porta fixa (127.0.0.1:48653), compartilhado por TODOS os
	// motores de nuvem, só pro Rust chamar via loopback; evita o problema de
	// descoberta de porta dinâmica entre os dois sidecars.
	cloudEngineMux := http.NewServeMux()
	onedriveengine.RegisterRoutes(cloudEngineMux)
	pcloudengine.RegisterRoutes(cloudEngineMux)
	cloudEngineMux.HandleFunc("/reconnect", reconnect.Handler)
	go func() {
		addr := fmt.Sprintf("127.0.0.1:%d", onedriveengine.EnginePort)
		if err := http.ListenAndServe(addr, cloudEngineMux); err != nil {
			log.Printf("motores de nuvem: falha ao subir listener em %s: %v", addr, err)
		}
	}()

	// A fila de downloads: restaura o que estava no banco quando o app fechou e começa a agendar.
	gateway := front.New(database)

	// Click'n'Load — portado de routes/clicknload.rs: listener próprio em
	// 127.0.0.1:9666. Os links entram pelo mesmo roteamento de POST /downloads
	// (o dono do host decide motor Go ou Rust). Se a porta estiver ocupada
	// (app do usuário aberto), avisa e segue sem derrubar o backend.
	clicknloadHandler := clicknload.NewHandler(database, gateway.AddDownloadPayload)
	go func() {
		addr := "127.0.0.1:9666"
		log.Printf("Click'n'Load ouvindo em %s", addr)
		if err := http.ListenAndServe(addr, clicknloadHandler); err != nil {
			log.Printf("Click'n'Load indisponível em %s: %v", addr, err)
		}
	}()

	r := mux.NewRouter()
	gateway.RegisterDownloads(r)
	// O relógio de um segundo da fila: velocidade no /stats/realtime, evento stats_tick e kill switch.
	gateway.StartTicker(context.Background())

	// Health — portado de routes/health.rs:7
	r.HandleFunc("/health", health.Handler).Methods("GET")

	// Stats — portado de routes/stats.rs:4 + stats.rs (StatsTick, realtime stats)
	r.HandleFunc("/stats/realtime", stats.Handler).Methods("GET")

	// System — portado de routes/system.rs (disk usage)
	r.HandleFunc("/system/disk", system.DiskUsageHandler).Methods("GET")
	r.HandleFunc("/system/disks", system.ListDisksHandler).Methods("GET")

	// Hash verify + Integrity — portado de hash_verify.rs + integrity.rs
	r.HandleFunc("/hash/verify", hashverify.Handler).Methods("POST")
	r.HandleFunc("/integrity/check", integrity.Handler).Methods("GET")

	// Links — portado de routes/links.rs (import-container .dlc/.ccf/.rsdf)
	r.HandleFunc("/links/import-container", links.Handler).Methods("POST")

	// Senhas de extração — antes em routes/archive_passwords.rs
	r.HandleFunc("/archive-passwords", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case http.MethodGet:
			passwords.ListHandler(w, req, database)
		case http.MethodPost:
			passwords.AddHandler(w, req, database)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "POST")
	r.HandleFunc("/archive-passwords/import", func(w http.ResponseWriter, req *http.Request) {
		passwords.ImportHandler(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/archive-passwords/success", func(w http.ResponseWriter, req *http.Request) {
		passwords.SuccessHandler(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/archive-passwords/delete", func(w http.ResponseWriter, req *http.Request) {
		passwords.ForgetHandler(w, req, database)
	}).Methods("POST")

	// Capturador de Links — persiste o texto bruto colado no app_kv (SQLite)
	r.HandleFunc("/capture-state", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			capturestate.Get(w, req, database)
		case "PUT":
			capturestate.Save(w, req, database)
		default:
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "PUT")

	// Packages — portado de routes/packages.rs
	r.HandleFunc("/packages", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			packages.ListPackages(w, req, database)
		case "POST":
			packages.CreatePackage(w, req, database)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "POST")
	r.HandleFunc("/packages/{id}", func(w http.ResponseWriter, req *http.Request) {
		// As rotas de pacote gravam no banco; o motor guarda uma cópia na memória, então ele é avisado
		// também (senão a lista só mostra o grupo certo depois de reiniciar o app).
		gateway.ReleasePackage(mux.Vars(req)["id"])
		packages.DeletePackage(w, req, database)
	}).Methods("DELETE")
	r.HandleFunc("/packages/{package_id}/assign/{download_id}", func(w http.ResponseWriter, req *http.Request) {
		vars := mux.Vars(req)
		gateway.SyncPackage(vars["download_id"], vars["package_id"])
		packages.AssignDownloadToPackage(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/packages/unassign/{download_id}", func(w http.ResponseWriter, req *http.Request) {
		gateway.SyncPackage(mux.Vars(req)["download_id"], "")
		packages.UnassignDownloadFromPackage(w, req, database)
	}).Methods("DELETE")

	// Providers — portado de routes/providers.rs
	r.HandleFunc("/providers", func(w http.ResponseWriter, req *http.Request) {
		providers.ListProviders(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/detect", func(w http.ResponseWriter, req *http.Request) {
		providers.DetectProvider(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/file-info", func(w http.ResponseWriter, req *http.Request) {
		providers.FileInfo(w, req, database)
	}).Methods("GET")
	// Cache de file-info: tabela compartilhada no SQLite; o Go atende as três
	// rotas (ler uma entrada, medir e limpar) com o mesmo filtro do Rust.
	r.HandleFunc("/file-info/cache", func(w http.ResponseWriter, req *http.Request) {
		providers.CachedFileInfo(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/file-info/cache/stats", func(w http.ResponseWriter, req *http.Request) {
		providers.FileInfoCacheStats(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/file-info/cache", func(w http.ResponseWriter, req *http.Request) {
		providers.ClearFileInfoCache(w, req, database)
	}).Methods("DELETE")

	// Proxy Intercept — portado de proxy_intercept.rs
	r.HandleFunc("/intercept", func(w http.ResponseWriter, req *http.Request) {
		proxyintercept.AddInterceptHandler(w, req, database, dbPath)
	}).Methods("POST")
	r.HandleFunc("/intercept/status", func(w http.ResponseWriter, req *http.Request) {
		proxyintercept.StatusHandler(w, req, database, dbPath)
	}).Methods("GET")
	r.HandleFunc("/intercept/history", func(w http.ResponseWriter, req *http.Request) {
		proxyintercept.HistoryHandler(w, req, database)
	}).Methods("GET")

	// WebSocket — portado de ws.rs
	r.HandleFunc("/ws", ws.Handler).Methods("GET")

	// Config — portado de routes/config.rs
	// Leituras de /config vêm do Go. Escritas vão aos DOIS: o Rust guarda parte
	// da configuração em memória (limites, porta do Tor) e o Go guarda o resto.
	r.HandleFunc("/config/public", func(w http.ResponseWriter, req *http.Request) {
		config.LoadPublicSettings(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/config/public", func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, `{"error":"corpo ilegível"}`, http.StatusBadRequest)
			return
		}
		var settings struct {
			MaxConcurrentDownloads int    `json:"maxConcurrentDownloads"`
			SpeedLimitKib          uint64 `json:"speedLimitKib"`
		}
		_ = json.Unmarshal(body, &settings)
		if settings.MaxConcurrentDownloads < 1 {
			settings.MaxConcurrentDownloads = 1
		}
		gateway.ApplyLimits(settings.MaxConcurrentDownloads, settings.SpeedLimitKib*1024)
		var tor models.PublicSettings
		if json.Unmarshal(body, &tor) == nil {
			gateway.ApplyGlobalTor(tor)
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		config.UpdatePublicSettings(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/config/secure", func(w http.ResponseWriter, req *http.Request) {
		config.LoadSecureSettings(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/config/secure", func(w http.ResponseWriter, req *http.Request) {
		config.UpdateSecureSettings(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/config/legacy-migrations", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			config.LoadLegacyMigrations(w, req, database)
		case "POST":
			config.RecordLegacyMigration(w, req, database)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "POST")
	// O limite de downloads simultâneos vale nos dois: o Rust agenda a fila
	// dele e o motor Go aplica o mesmo número quando está ligado.
	r.HandleFunc("/config/downloads", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			MaxConcurrentDownloads *int    `json:"max_concurrent_downloads"`
			SpeedLimitKib          *uint64 `json:"speed_limit_kib"`
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		if body.MaxConcurrentDownloads != nil {
			limit := *body.MaxConcurrentDownloads
			if limit < 1 {
				limit = 1
			}
			gateway.ApplyMaxConcurrent(limit)
		}
		if body.SpeedLimitKib != nil {
			gateway.ApplySpeedLimit(*body.SpeedLimitKib * 1024)
		}
		w.WriteHeader(http.StatusNoContent)
	}).Methods("POST")
	r.HandleFunc("/config/test-proxy", func(w http.ResponseWriter, req *http.Request) {
		config.TestProxy(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/config/tor-runtime", func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, `{"error":"corpo ilegível"}`, http.StatusBadRequest)
			return
		}
		var payload struct {
			SocksPort *int `json:"socks_port"`
		}
		_ = json.Unmarshal(body, &payload)
		port := uint16(0)
		if payload.SocksPort != nil && *payload.SocksPort > 0 {
			port = uint16(*payload.SocksPort)
		}
		gateway.SetTorPort(port)
		req.Body = io.NopCloser(bytes.NewReader(body))
		config.UpdateTorRuntime(w, req, database)
	}).Methods("POST")

	// Captcha — portado de routes/captcha.rs
	r.HandleFunc("/captcha", func(w http.ResponseWriter, req *http.Request) {
		captcha.CaptchaPage(w, req)
	}).Methods("GET")
	// O token acorda quem guarda o download na memória. Se o id é do motor, o
	// Go reenfileira. Os outros continuam no Rust.
	r.HandleFunc("/captcha/submit", gateway.SubmitCaptcha).Methods("POST")

	// History — portado de routes/history.rs
	r.HandleFunc("/history", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			history.ListHistory(w, req, database)
		case "POST":
			history.SaveHistory(w, req, database)
		case "DELETE":
			history.ClearHistory(w, req, database)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "POST", "DELETE")
	r.HandleFunc("/history/hosts", func(w http.ResponseWriter, req *http.Request) {
		history.ListHistoryHosts(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/history/item", func(w http.ResponseWriter, req *http.Request) {
		history.UpsertHistoryItem(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/history/{id}", func(w http.ResponseWriter, req *http.Request) {
		history.DeleteHistoryItem(w, req, database)
	}).Methods("DELETE")

	// Torrents — portado só em Go (feature nova, sem equivalente em Rust)
	r.HandleFunc("/torrents", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			torrentapi.List(w, req, torrentEngine)
		case "POST":
			torrentapi.Add(w, req, torrentEngine)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "POST")
	r.HandleFunc("/torrents/{id}", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			torrentapi.Get(w, req, torrentEngine)
		case "DELETE":
			torrentapi.Remove(w, req, torrentEngine)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "DELETE")
	r.HandleFunc("/torrents/{id}/pause", func(w http.ResponseWriter, req *http.Request) {
		torrentapi.Pause(w, req, torrentEngine)
	}).Methods("POST")
	r.HandleFunc("/torrents/{id}/resume", func(w http.ResponseWriter, req *http.Request) {
		torrentapi.Resume(w, req, torrentEngine)
	}).Methods("POST")
	r.HandleFunc("/torrents/{id}/recheck", func(w http.ResponseWriter, req *http.Request) {
		torrentapi.Recheck(w, req, torrentEngine)
	}).Methods("POST")
	r.HandleFunc("/torrents/{id}/select-files", func(w http.ResponseWriter, req *http.Request) {
		torrentapi.SelectFiles(w, req, torrentEngine)
	}).Methods("POST")
	r.HandleFunc("/torrents/{id}/peers", func(w http.ResponseWriter, req *http.Request) {
		torrentapi.Peers(w, req, torrentEngine)
	}).Methods("GET")

	c := cors.New(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
	})
	handler := c.Handler(r)

	// Liga em porta aleatória como Rust faz, e imprime READY:{"port":...}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	// Mensagem compatível com backend-runtime.ts parseRustReadyPort
	fmt.Printf("READY:{\"port\":%d}\n", port)
	log.Printf("Go: ouvindo em 127.0.0.1:%d (DB %s)", port, dbPath)

	// Também sinaliza compatibilidade com Rust (PORT:... para fallback)
	fmt.Printf("PORT:%d\n", port)

	// Descoberta para scripts: grava a porta PÚBLICA ao lado do banco. O Rust
	// não grava este arquivo quando roda atrás do Go (GDL_LEGACY_MODE=1).
	_ = os.WriteFile(filepath.Join(filepath.Dir(dbPath), "api-port"), []byte(strconv.Itoa(port)), 0o644)

	if err := http.Serve(ln, handler); err != nil {
		log.Fatalf("http serve: %v", err)
	}
}

// Pequeno helper para manter compatibilidade com db.Open que já faz _journal_mode=WAL
var _ = json.Marshal
var _ = sql.ErrNoRows

// exitWithParent encerra o backend quando o processo que o subiu (o Electron) morre sem avisar, por
// exemplo num Ctrl+C no terminal de desenvolvimento ou num travamento do app. Sem isso o backend
// ficaria órfão, segurando a porta e o banco. Só vale quando o Electron pede (GDL_EXIT_WITH_PARENT=1):
// quem sobe o backend à mão num terminal não quer que ele morra junto com o shell. No Windows o pai
// não muda quando morre, então lá o Electron mata a árvore de processos.
func exitWithParent() {
	if os.Getenv("GDL_EXIT_WITH_PARENT") != "1" || runtime.GOOS == "windows" {
		return
	}
	parent := os.Getppid()
	go func() {
		for range time.Tick(2 * time.Second) {
			if os.Getppid() != parent {
				log.Printf("o processo que me iniciou terminou; encerrando")
				os.Exit(0)
			}
		}
	}()
}
