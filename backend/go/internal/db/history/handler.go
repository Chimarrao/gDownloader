// Package history atende o histórico de downloads: listagem com busca e
// filtros, lista de hosts distintos, gravação (substituição em massa e upsert
// de um item), remoção de um item e limpeza total.
//
// As rotas HTTP ficam neste único handler.go; o SQL de verdade está em
// internal/db/history.go. Em termos de PHP, este arquivo seria o controller e
// o pacote db seria o model/DAO. Os textos de erro das respostas JSON são os
// mesmos do Rust porque a interface os mostra ao usuário.
package history

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"

	"gdownloader-go/internal/db"
)

// ListHistory atende GET /history. Lê da query string os filtros opcionais
// q (busca FTS), host, from e to, mais page (base 0) e pageSize (aceita também
// o antigo page_size); sem pageSize usa 80. Converte cada filtro preenchido em
// ponteiro para o db.SearchHistory distinguir "ausente" de "vazio". Em falha
// do banco responde 500 com a mensagem que a interface conhece; com histórico
// vazio responde o array JSON [].
func ListHistory(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	q := r.URL.Query()
	qq := q.Get("q")
	host := q.Get("host")
	from := q.Get("from")
	to := q.Get("to")
	page, _ := strconv.Atoi(q.Get("page"))
	// A interface manda pageSize (camelCase), o Rust também aceitava page_size.
	pageSizeRaw := q.Get("pageSize")
	if pageSizeRaw == "" {
		pageSizeRaw = q.Get("page_size")
	}
	pageSize, _ := strconv.Atoi(pageSizeRaw)
	if pageSize == 0 {
		pageSize = 80
	}
	var qp, hp, fp, tp *string
	if qq != "" {
		qp = &qq
	}
	if host != "" {
		hp = &host
	}
	if from != "" {
		fp = &from
	}
	if to != "" {
		tp = &to
	}
	items, err := db.SearchHistory(database, qp, hp, fp, tp, page, pageSize)
	if err != nil {
		http.Error(w, `{"error":"Falha ao carregar histórico"}`, http.StatusInternalServerError)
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

// ListHistoryHosts atende GET /history/hosts e devolve o array JSON dos hosts
// distintos do histórico, para preencher o filtro de host na tela. Em erro do
// banco responde 500; quando não há hosts devolve [] em vez de null.
func ListHistoryHosts(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	hosts, err := db.ListHistoryHosts(database)
	if err != nil {
		http.Error(w, `{"error":"Falha ao carregar hosts"}`, http.StatusInternalServerError)
		return
	}
	if hosts == nil {
		hosts = []string{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(hosts)
}

// SaveHistory atende POST /history e substitui TODO o histórico pelo array
// JSON enviado no corpo (importação/backup). O corpo é lido como RawMessage e
// decodificado dentro de db.ReplaceHistoryRaw; JSON inválido devolve 400 e
// falha de banco devolve 500. Em sucesso responde 204 sem corpo.
func SaveHistory(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		http.Error(w, `{"error":"JSON inválido"}`, http.StatusBadRequest)
		return
	}
	if err := db.ReplaceHistoryRaw(database, raw); err != nil {
		http.Error(w, `{"error":"Falha ao salvar histórico"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UpsertHistoryItem atende POST /history/item e insere ou atualiza UM item de
// histórico (o id decide: se já existe, os campos são sobrescritos). Responde
// 400 para JSON inválido, 500 se o banco falhar e 204 no sucesso.
func UpsertHistoryItem(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		http.Error(w, `{"error":"JSON inválido"}`, http.StatusBadRequest)
		return
	}
	if err := db.UpsertHistoryItemRaw(database, raw); err != nil {
		http.Error(w, `{"error":"Falha ao salvar item"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeleteHistoryItem atende DELETE /history/{id} e remove uma entrada do
// histórico. O id vem do PathValue (Go 1.22+); se o roteador não o preencheu
// (rota registrada sem wildcard, como no repasse), ele é extraído à mão do
// caminho depois de "/history/". Erro do banco responde 500; sucesso, 204.
func DeleteHistoryItem(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	id := r.PathValue("id")
	if id == "" {
		// Fallback para mux Vars
		id = r.URL.Path[len("/history/"):]
	}
	if err := db.DeleteHistoryItem(database, id); err != nil {
		http.Error(w, `{"error":"Falha ao remover"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ClearHistory atende DELETE /history e apaga todo o histórico de uma vez.
// Falha do banco responde 500; sucesso responde 204 sem corpo.
func ClearHistory(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	if err := db.ClearHistory(database); err != nil {
		http.Error(w, `{"error":"Falha ao limpar"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
