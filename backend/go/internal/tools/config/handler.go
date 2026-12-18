// Package config atende as rotas /config/*: lê e grava configurações públicas
// e credenciais (JSON guardado por chave na tabela app_kv do SQLite), registra
// migrações antigas já aplicadas e repassa a porta SOCKS do Tor ao motor de
// torrents. Os limites da fila que o Rust mantém em memória continuam sendo
// aplicados pelo main.go, que manda as escritas aos dois backends.
package config

import (
	"database/sql"
	"encoding/json"
	"net/http"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/providers/torrent/torrentengine"
)

// torrentEngine é o motor de torrents do processo, guardado aqui para que
// UpdateTorRuntime avise a porta SOCKS quando o usuário liga ou desliga o Tor.
// O main preenche uma vez antes de subir o servidor; por isso não há mutex.
var torrentEngine *torrentengine.Engine

// SetTorrentEngine guarda o motor que receberá a porta SOCKS do Tor em
// POST /config/tor-runtime. É chamado uma vez no main antes do servidor
// começar a atender; nil desliga esse repasse (a rota ainda responde 204).
func SetTorrentEngine(e *torrentengine.Engine) {
	torrentEngine = e
}

// LoadPublicSettings atende GET /config/public: lê o JSON da chave
// public_settings em app_kv e responde 200 com o objeto, ou 500 com
// {"error":"Falha ao carregar settings"} se a linha não existir ou estiver
// corrompida. A mensagem é a mesma do Rust, pois a interface a mostra.
func LoadPublicSettings(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	s, err := db.LoadPublicSettings(database)
	if err != nil {
		http.Error(w, `{"error":"Falha ao carregar settings"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s)
}

// LoadSecureSettings atende GET /config/secure: lê as credenciais guardadas
// na chave secure_settings e responde 200 com o objeto, ou 500 com
// {"error":"Falha ao carregar credenciais"} quando a leitura ou o JSON falham.
func LoadSecureSettings(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	s, err := db.LoadSecureSettings(database)
	if err != nil {
		http.Error(w, `{"error":"Falha ao carregar credenciais"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s)
}

// LoadLegacyMigrations atende GET /config/legacy-migrations: lista as
// migrações de configuração antigas já registradas, em ordem de versão, e
// responde 500 com {"error":"Falha ao carregar migrações"} se a consulta
// falhar. Quando não há nenhuma, devolve [] (lista vazia, nunca null).
func LoadLegacyMigrations(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	items, err := db.LoadLegacyMigrations(database)
	if err != nil {
		http.Error(w, `{"error":"Falha ao carregar migrações"}`, http.StatusInternalServerError)
		return
	}
	if items == nil {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("[]"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(items)
}

// UpdatePublicSettings atende POST /config/public: aceita só um objeto JSON
// (corpo inválido, número, array etc. recebem 400 {"error":"JSON inválido"}),
// grava o texto bruto na chave public_settings — preservando campos que o Go
// ainda não conhece, pois o corpo inteiro vai para o SQLite — e responde 204.
// Se a gravação falhar, devolve 500 {"error":"Falha ao salvar"}.
func UpdatePublicSettings(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		http.Error(w, `{"error":"JSON inválido"}`, http.StatusBadRequest)
		return
	}
	var tmp map[string]any
	if err := json.Unmarshal(raw, &tmp); err != nil {
		http.Error(w, `{"error":"JSON inválido"}`, http.StatusBadRequest)
		return
	}
	if err := db.SaveRawSettings(database, "public_settings", raw); err != nil {
		http.Error(w, `{"error":"Falha ao salvar"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UpdateSecureSettings atende POST /config/secure: decodifica qualquer JSON
// válido (400 {"error":"JSON inválido"} se o corpo não for JSON), grava na
// chave secure_settings via SaveRawSettings e responde 204. Diferente de
// /config/public, não exige que o JSON seja um objeto. Falha de banco vira
// 500 {"error":"Falha ao salvar credenciais"}.
func UpdateSecureSettings(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		http.Error(w, `{"error":"JSON inválido"}`, http.StatusBadRequest)
		return
	}
	if err := db.SaveRawSettings(database, "secure_settings", raw); err != nil {
		http.Error(w, `{"error":"Falha ao salvar credenciais"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RecordLegacyMigration atende POST /config/legacy-migrations: lê {version,
// name} (400 {"error":"JSON inválido"} se o corpo não for JSON) e registra a
// migração de forma idempotente (repetir a mesma versão não altera nada). A
// interface confia neste 204 para não reaplicar a migração. Falha de banco
// vira 500 {"error":"Falha ao registrar migração"}.
func RecordLegacyMigration(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var req struct {
		Version int64  `json:"version"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"JSON inválido"}`, http.StatusBadRequest)
		return
	}
	if err := db.MarkLegacyMigration(database, req.Version, req.Name); err != nil {
		http.Error(w, `{"error":"Falha ao registrar migração"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UpdateDownloadConfig é o handler do Go para POST /config/downloads. Hoje
// responde sempre 204 sem gravar nada: o Rust guarda os limites em memória e
// o main.go aplica os mesmos números no motor Go ao encaminhar a requisição.
// Mantido exportado para completar o contrato da rota.
func UpdateDownloadConfig(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	w.WriteHeader(http.StatusNoContent)
}

// torRuntimeRequest é o corpo de POST /config/tor-runtime. SocksPort é
// ponteiro para distinguir "campo ausente" de zero, mas os dois casos viram
// porta 0 (Tor desligado); null também resulta em 0.
type torRuntimeRequest struct {
	SocksPort *int `json:"socks_port"`
}

// UpdateTorRuntime atende POST /config/tor-runtime no lado Go: lê socks_port
// (JSON inválido é ignorado e vira porta 0) e, se houver motor de torrents
// registrado, avisa a porta SOCKS que torrents com tor_required devem usar.
// Não inicia nem para o Tor — a decisão é do usuário na interface — e sempre
// responde 204 sem corpo, como o Rust.
func UpdateTorRuntime(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var req torRuntimeRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if torrentEngine != nil {
		port := 0
		if req.SocksPort != nil {
			port = *req.SocksPort
		}
		torrentEngine.SetTorSocksPort(port)
	}
	w.WriteHeader(http.StatusNoContent)
}

// TestProxy atende o contrato de GET /config/test-proxy com a resposta fixa
// {"ip":"127.0.0.1","isTor":false}, pois o teste real de rede é feito pelo
// Rust (a rota hoje é repassada a ele no main.go). Fica aqui para o dia em
// que o proxy passar a ser testado pelo Go.
func TestProxy(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"ip":    "127.0.0.1",
		"isTor": false,
	})
}
