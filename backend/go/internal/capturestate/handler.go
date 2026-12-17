// Package capturestate persiste o texto bruto colado no Capturador de Links
// no SQLite (tabela app_kv), para sobreviver a reinícios do app. Antes esse
// texto vivia só em memória no Vue (LinkGrabber.vue), então um restart apagava
// tudo que ainda não tinha ido para a fila.
//
// São duas rotas: GET e POST /capture-state. O valor é um único JSON
// {"text": "..."} guardado sob a chave kvKey.
package capturestate

import (
	"database/sql"
	"encoding/json"
	"net/http"

	"gdownloader-go/internal/db"
)

// kvKey é a chave usada em app_kv para o texto do Capturador de Links; mudar
// este nome perde o estado salvo de todos os usuários.
const kvKey = "capture_links_input"

// payload é o formato JSON trocado com a interface: só o texto colado. A
// mesma struct serve de corpo de entrada (POST) e de resposta (GET).
type payload struct {
	Text string `json:"text"`
}

// Get atende GET /capture-state e devolve o texto salvo como {"text":"..."}.
// Se a chave ainda não existe, o db.KV devolve texto vazio e a resposta é
// {"text":""}; erro do banco responde 500 com a mensagem que a interface lê.
func Get(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	text, _, err := db.KV(database, kvKey)
	if err != nil {
		http.Error(w, `{"error":"Falha ao carregar links capturados"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(payload{Text: text})
}

// Save atende POST /capture-state: decodifica o corpo {"text": "..."} e grava
// (upsert) na chave kvKey de app_kv, substituindo o texto anterior. Responde
// 400 para corpo inválido, 500 se o banco falhar e {"ok":true} no sucesso.
func Save(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var body payload
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"Corpo inválido"}`, http.StatusBadRequest)
		return
	}
	if err := db.SetKV(database, kvKey, body.Text); err != nil {
		http.Error(w, `{"error":"Falha ao salvar links capturados"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}
