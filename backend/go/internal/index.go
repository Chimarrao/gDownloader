// Package front é a porta de entrada do backend: junta a fila de downloads (o motor) com o resto da
// API HTTP. O processo Rust que atendia a fila e o banco foi apagado; tudo é Go.
//
// Este arquivo liga o motor na partida (lê as configurações, restaura a fila do banco) e expõe os
// pontos que o main.go chama: registrar as rotas /downloads, entregar o token de captcha, aplicar as
// configurações que mudam o comportamento da fila (limites, Tor) e adicionar links vindos do
// Click'n'Load.
package front

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/engine"
	"gdownloader-go/internal/models"
)

// Front é a fila de downloads ligada à API.
type Front struct {
	motor *engine.Service
}

// New cria a fila sobre o banco: aplica o botão Tor das configurações, restaura os downloads que
// estavam na fila quando o app fechou (os que baixavam voltam pendentes) e começa a agendar.
func New(database *sql.DB) *Front {
	motor := engine.New(database, 0)
	if settings, err := db.LoadPublicSettings(database); err == nil {
		motor.SetGlobalTor(settings.ProxyMode == "tor" && settings.StartTor, settings.ProxyHost, settings.ProxyPort)
		motor.SetLimits(int(settings.MaxConcurrentDownloads), settings.SpeedLimitKib*1024)
	}
	if err := motor.Restore(context.Background()); err != nil {
		log.Printf("fila de downloads: falha ao restaurar: %v", err)
	}
	return &Front{motor: motor}
}

// RegisterDownloads liga no roteador todas as rotas /downloads (adicionar, listar, pausar, retomar,
// mover, duplicados, links conhecidos...).
func (f *Front) RegisterDownloads(router *mux.Router) {
	engine.Register(router, f.motor)
}

// StartTicker liga o relógio de um segundo da fila (estatísticas, stats_tick e kill switch do Tor).
// Roda até o contexto acabar.
func (f *Front) StartTicker(ctx context.Context) {
	go f.motor.RunTicker(ctx)
}

// AddDownloadPayload adiciona um download a partir do corpo JSON de POST /downloads e devolve o
// status e o corpo da resposta. O Click'n'Load usa isto para os links entrarem pela mesma fila.
func (f *Front) AddDownloadPayload(ctx context.Context, payload []byte) (int, []byte) {
	return f.motor.AddPayload(ctx, payload)
}

// SubmitCaptcha atende POST /captcha/submit: entrega o token resolvido ao download e o devolve à fila.
func (f *Front) SubmitCaptcha(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "corpo ilegível")
		return
	}
	var payload struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		writeJSONError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if !f.motor.Has(payload.ID) {
		writeJSONError(w, http.StatusNotFound, "Download não encontrado")
		return
	}
	if err := f.motor.SubmitCaptcha(payload.ID, payload.Token); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// writeJSONError devolve o formato de erro da API ({"error": "..."}) com o status HTTP indicado,
// para a interface mostrar a mensagem certa.
func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// SyncPackage avisa a fila de que um download entrou (ou saiu, com packageID vazio) de um pacote.
// As rotas /packages só gravam no banco; sem este aviso a lista da fila ficava desatualizada.
func (f *Front) SyncPackage(downloadID, packageID string) {
	f.motor.SyncPackage(downloadID, packageID)
}

// ReleasePackage avisa a fila de que um pacote foi apagado: os itens dele ficam sem grupo.
func (f *Front) ReleasePackage(packageID string) {
	f.motor.ReleasePackage(packageID)
}

// ApplyLimits repassa o teto de downloads simultâneos e a banda total (bytes/s; 0 não limita).
func (f *Front) ApplyLimits(maxConcurrent int, globalBytesPerSec uint64) {
	f.motor.SetLimits(maxConcurrent, globalBytesPerSec)
}

// ApplyMaxConcurrent muda só o máximo de downloads simultâneos. Não zera a banda.
func (f *Front) ApplyMaxConcurrent(maxConcurrent int) {
	f.motor.SetMaxConcurrent(maxConcurrent)
}

// ApplySpeedLimit muda só o teto total de banda (bytes/s; 0 = livre).
func (f *Front) ApplySpeedLimit(bytesPerSec uint64) {
	f.motor.SetGlobalSpeedLimit(bytesPerSec)
}

// ApplyGlobalTor repassa o botão Tor do app (proxyMode "tor" com startTor ligado), lido das
// configurações públicas que acabaram de ser gravadas. Não inicia o Tor.
func (f *Front) ApplyGlobalTor(settings models.PublicSettings) {
	f.motor.SetGlobalTor(settings.ProxyMode == "tor" && settings.StartTor, settings.ProxyHost, settings.ProxyPort)
}

// SetTorPort repassa a porta SOCKS do Tor isolado que o app abriu (0 = fechado). Não inicia o Tor.
func (f *Front) SetTorPort(port uint16) {
	f.motor.SetTorPort(port)
}
