package proxyintercept

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/models"
)

// InterceptStatus é a resposta de GET /intercept/status: Enabled informa se o
// modo proxy_only está ligado (ou seja, se o proxy deve interceptar), ProxyAddr
// é o endereço local do proxy, CACertPath é o PEM da CA local a instalar no
// sistema e History traz as últimas capturas registradas (até 80).
type InterceptStatus struct {
	Enabled    bool                     `json:"enabled"`
	ProxyAddr  string                   `json:"proxyAddr"`
	CACertPath string                   `json:"caCertPath"`
	History    []map[string]interface{} `json:"history"`
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// StatusHandler atende GET /intercept/status e devolve o estado atual do
// interceptador: se o modo proxy_only está ativo, o endereço do proxy, o
// caminho do certificado da CA local (criando a CA sob demanda) e as últimas
// capturas. Erros ao preparar a CA não impedem a resposta, o caminho vem vazio.
func StatusHandler(w http.ResponseWriter, r *http.Request, database *sql.DB, dbPath string) {
	settings := loadSettings(database)
	history := loadHistory(database)
	caPath, _ := ensureCAFiles(dbPath)
	writeJSON(w, http.StatusOK, InterceptStatus{
		Enabled:    settings.InterceptMode == "proxy_only",
		ProxyAddr:  ProxyAddr,
		CACertPath: caPath,
		History:    history,
	})
}

// HistoryHandler atende GET /intercept/history e devolve, em JSON, as últimas
// capturas registradas pelo proxy ou adicionadas manualmente (até 80, da mais
// recente para a mais antiga).
func HistoryHandler(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	history := loadHistory(database)
	writeJSON(w, http.StatusOK, history)
}

// AddInterceptHandler atende POST /intercept: recebe URL, cabeçalhos e dados
// de conteúdo enviados pelo agente/page interceptador, recusa domínios na
// blocklist, deriva o nome do arquivo da URL quando não informado, grava a
// captura com status "queued" e devolve o item criado. O enfileiramento real
// do download fica no motor/Rust; aqui só fica o registro no histórico.
func AddInterceptHandler(w http.ResponseWriter, r *http.Request, database *sql.DB, dbPath string) {
	var req struct {
		URL           string            `json:"url"`
		Method        *string           `json:"method"`
		Headers       map[string]string `json:"headers"`
		ContentType   *string           `json:"contentType"`
		ContentLength *uint64           `json:"contentLength"`
		Filename      *string           `json:"filename"`
		Source        *string           `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	settings := loadSettings(database)
	if isBlocked(req.URL, &settings) {
		writeError(w, http.StatusForbidden, "Domínio bloqueado nas exceções do interceptor")
		return
	}
	filename := ""
	if req.Filename != nil && *req.Filename != "" {
		filename = *req.Filename
	} else {
		filename = filenameFromURL(req.URL)
	}
	mimeType := ""
	if req.ContentType != nil {
		mimeType = *req.ContentType
	}
	size := uint64(0)
	if req.ContentLength != nil {
		size = *req.ContentLength
	}
	id, createdAt := recordIntercept(database, req.URL, filename, mimeType, size)
	item := map[string]interface{}{
		"id": id, "url": req.URL, "filename": filename, "mimeType": mimeType, "size": size, "status": "queued", "createdAt": createdAt,
	}
	writeJSON(w, http.StatusOK, item)
}

// recordIntercept grava uma captura como "queued" em intercept_history e
// devolve o id e o createdAt (segundos Unix) usados no item JSON. Falhas de
// escrita são ignoradas de propósito: a resposta ao cliente sai mesmo que o
// histórico não possa ser gravado.
func recordIntercept(database *sql.DB, rawURL, filename, contentType string, size uint64) (string, uint64) {
	id := uuid.New().String()
	createdAt := uint64(time.Now().Unix())
	_ = db.InsertInterceptHistory(database, id, rawURL, filename, contentType, size, "queued", createdAt)
	return id, createdAt
}

// loadSettings lê as configurações públicas do banco; se a leitura falhar,
// devolve o valor zero (interceptação desligada e listas vazias) para as rotas
// continuarem respondendo em vez de falharem.
func loadSettings(database *sql.DB) models.PublicSettings {
	s, err := db.LoadPublicSettings(database)
	if err != nil {
		return models.PublicSettings{}
	}
	return s
}

// loadHistory busca até 80 capturas no banco e devolve uma lista vazia (nunca
// nil) quando não há tabela/registros ou a consulta falha, para o JSON sair
// como [] em vez de null.
func loadHistory(database *sql.DB) []map[string]interface{} {
	h, err := db.ListInterceptHistory(database, 80)
	if err != nil {
		return []map[string]interface{}{}
	}
	return h
}
