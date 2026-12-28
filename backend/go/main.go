// Package main é o processo do backend Go: abre o banco, liga a fila de downloads e serve a API
// (REST + WebSocket) que a interface usa. Os arquivos routes_*.go registram as rotas por assunto.
package main

import (
	"context"
	"database/sql"
	"fmt"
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
	"gdownloader-go/internal/db"
	"gdownloader-go/internal/db/migrations"
	"gdownloader-go/internal/helpers/applog"
	"gdownloader-go/internal/providers/sites/engines/onedriveengine"
	"gdownloader-go/internal/providers/sites/engines/pcloudengine"
	"gdownloader-go/internal/providers/torrent/torrentengine"
	"gdownloader-go/internal/tools/clicknload"
	"gdownloader-go/internal/tools/config"
	"gdownloader-go/internal/tools/proxyintercept"
	"gdownloader-go/internal/tools/reconnect"
)

// main sobe o backend: log em arquivo, banco e migrações, serviços de fundo, a fila de downloads, o
// roteador e o servidor HTTP numa porta aleatória (impressa em READY:{"port":N} para o Electron).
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
	if err := migrations.Run(database); err != nil {
		log.Fatalf("falha nas migrações: %v", err)
	}
	log.Printf("Go: migrações ok, DB=%s", dbPath)

	torrentEngine := startBackground(database, dbPath)
	// A fila de downloads: restaura o que estava no banco quando o app fechou e começa a agendar.
	gateway := front.New(database)
	startClickNLoad(database, gateway)
	// O relógio de um segundo da fila: velocidade no /stats/realtime, evento stats_tick e kill switch.
	gateway.StartTicker(context.Background())

	router := mux.NewRouter()
	gateway.RegisterDownloads(router)
	registerFileRoutes(router, database)
	registerQueueRoutes(router, database, gateway)
	registerSiteRoutes(router, database, dbPath)
	registerConfigRoutes(router, database, gateway)
	registerTorrentRoutes(router, torrentEngine)
	serve(router, dbPath)
}

// startBackground liga o que roda por conta própria: o checkpoint do WAL, o proxy de interceptação, o
// cliente de torrent e o listener fixo dos motores de nuvem. Devolve o motor de torrent, que as rotas usam.
func startBackground(database *sql.DB, dbPath string) *torrentengine.Engine {
	// A cada 2 min o WAL do SQLite é truncado para o arquivo não inflar.
	go func() {
		ticker := time.NewTicker(120 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			db.CheckpointWAL(database)
		}
	}()
	proxyintercept.SpawnInterceptProxyManager(database, dbPath)

	// Torrents: cliente BitTorrent em Go puro (anacrolix/torrent), sem programa externo. O controle dos
	// pedaços baixados fica numa pasta do app, não na pasta de downloads.
	torrentEngine := torrentengine.NewEngine(database)
	torrentEngine.SetPieceCompletionDir(filepath.Join(filepath.Dir(dbPath), "torrent"))
	torrentEngine.LoadPersisted()
	config.SetTorrentEngine(torrentEngine)

	// Motores de nuvem (OneDrive e pCloud) e o reconnect: listener em porta fixa (127.0.0.1:48653).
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
	return torrentEngine
}

// startClickNLoad liga o Click'n'Load em 127.0.0.1:9666: os links que o JDownloader/extensões mandam
// entram na mesma fila de POST /downloads. Porta ocupada (outro app aberto) só avisa e segue.
func startClickNLoad(database *sql.DB, gateway *front.Front) {
	handler := clicknload.NewHandler(database, gateway.AddDownloadPayload)
	go func() {
		addr := "127.0.0.1:9666"
		log.Printf("Click'n'Load ouvindo em %s", addr)
		if err := http.ListenAndServe(addr, handler); err != nil {
			log.Printf("Click'n'Load indisponível em %s: %v", addr, err)
		}
	}()
}

// serve escuta numa porta aleatória, avisa o Electron (READY e PORT na saída), grava a porta em
// api-port ao lado do banco (para scripts) e atende as requisições até o processo acabar.
func serve(router *mux.Router, dbPath string) {
	handler := cors.New(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
	}).Handler(router)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	// O Electron lê o READY (formato JSON) e, de reserva, o PORT.
	fmt.Printf("READY:{\"port\":%d}\n", port)
	log.Printf("Go: ouvindo em 127.0.0.1:%d (DB %s)", port, dbPath)
	fmt.Printf("PORT:%d\n", port)
	_ = os.WriteFile(filepath.Join(filepath.Dir(dbPath), "api-port"), []byte(strconv.Itoa(port)), 0o644)
	if err := http.Serve(ln, handler); err != nil {
		log.Fatalf("http serve: %v", err)
	}
}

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
