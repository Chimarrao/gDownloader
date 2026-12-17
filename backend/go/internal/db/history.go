package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"gdownloader-go/internal/models"
)

// HistoryHost tira o host de uma URL do jeito do Rust: sem esquema, sem
// usuário, sem porta e sem o prefixo www. Vazio vira o host gravado quando
// o item chega sem host.
func HistoryHost(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err == nil && parsed.Host != "" {
		host := parsed.Hostname()
		host = strings.TrimPrefix(strings.ToLower(host), "www.")
		return host
	}
	withoutScheme := rawURL
	if _, rest, ok := strings.Cut(rawURL, "://"); ok {
		withoutScheme = rest
	}
	authority := strings.SplitN(withoutScheme, "/", 2)[0]
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = authority[at+1:]
	}
	host := strings.SplitN(authority, ":", 2)[0]
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www.")
}

// FTSMatchQuery monta a consulta FTS5 do Rust: cada termo vira "termo"*
// e caracteres estranhos saem, para a busca não quebrar o MATCH.
func FTSMatchQuery(raw string) string {
	var terms []string
	for _, term := range strings.Fields(raw) {
		var cleaned strings.Builder
		for _, ch := range term {
			if unicode.IsLetter(ch) || unicode.IsDigit(ch) || ch == '.' || ch == '-' || ch == '_' || ch == '@' {
				cleaned.WriteRune(ch)
			}
		}
		if cleaned.Len() == 0 {
			continue
		}
		terms = append(terms, `"`+strings.ReplaceAll(cleaned.String(), `"`, `""`)+`"*`)
	}
	return strings.Join(terms, " ")
}

// SearchHistory lista o histórico com os mesmos filtros do Rust: página de
// no máximo 200, host comparado em minúsculas, e o dia final inclui o dia inteiro.
// q busca no índice FTS5 (history_fts), host exige igualdade sem diferenciar
// maiúsculas, from/to comparam a coluna date em texto; devolve no máximo
// pageSize itens da página pedida (page começa em 0), do mais recente para o
// mais antigo. Os erros já vêm com contexto ("buscar histórico", "ler
// histórico", "iterar histórico") para o handler mostrar/logar.
func SearchHistory(database *sql.DB, q, host, from, to *string, page, pageSize int) ([]models.HistoryItem, error) {
	page, pageSize = normalizeHistoryPage(page, pageSize)
	fromClause, where, args := historyWhere(q, host, from, to)
	query := buildHistoryQuery(fromClause, where)
	args = append(args, pageSize, page*pageSize)

	rows, err := database.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("buscar histórico: %w", err)
	}
	defer rows.Close()
	return scanHistoryRows(rows)
}

// normalizeHistoryPage ajusta a paginação aos limites do Rust: página negativa
// vira 0, tamanho abaixo de 1 vira 80 e acima de 200 é cortado em 200, para a
// interface não pedir o histórico inteiro de uma vez.
func normalizeHistoryPage(page, pageSize int) (int, int) {
	if page < 0 {
		page = 0
	}
	if pageSize < 1 {
		pageSize = 80
	}
	if pageSize > 200 {
		pageSize = 200
	}
	return page, pageSize
}

// historyWhere traduz os filtros opcionais da busca em pedaços de SQL: devolve
// a origem (a tabela, com JOIN no índice FTS5 quando q tem termos válidos) e a
// lista de condições WHERE com os argumentos na mesma ordem. Filtros nil ou em
// branco são ignorados; o dia final com 10 caracteres (AAAA-MM-DD) ganha o
// sufixo T23:59:59.999Z para incluir o dia inteiro.
func historyWhere(q, host, from, to *string) (string, []string, []any) {
	var where []string
	var args []any
	fromClause := "download_history h"
	if q != nil {
		if match := FTSMatchQuery(*q); match != "" {
			fromClause = "download_history h JOIN history_fts ON history_fts.rowid = h.rowid"
			where = append(where, "history_fts MATCH ?")
			args = append(args, match)
		}
	}
	if host != nil && strings.TrimSpace(*host) != "" {
		where = append(where, "h.host = ?")
		args = append(args, strings.ToLower(strings.TrimSpace(*host)))
	}
	if from != nil && strings.TrimSpace(*from) != "" {
		where = append(where, "h.date >= ?")
		args = append(args, strings.TrimSpace(*from))
	}
	if to != nil && strings.TrimSpace(*to) != "" {
		end := strings.TrimSpace(*to)
		if len(end) == 10 {
			end += "T23:59:59.999Z"
		}
		where = append(where, "h.date <= ?")
		args = append(args, end)
	}
	return fromClause, where, args
}

// buildHistoryQuery monta o SELECT final do histórico a partir da origem e das
// condições de historyWhere, com ordenação estável (data e depois updated_at)
// e os dois últimos placeholders reservados para LIMIT e OFFSET.
func buildHistoryQuery(fromClause string, where []string) string {
	query := fmt.Sprintf(`SELECT h.id, h.url, h.title, h.host, h.thumbnail, h.date, h.format_id, h.output_path, h.sha256_hash FROM %s`, fromClause)
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY h.date DESC, h.updated_at DESC LIMIT ? OFFSET ?"
	return query
}

// scanHistoryRows percorre as linhas devolvidas por SearchHistory e monta os
// HistoryItem, convertendo host, output_path e sha256_hash de NULL para valor
// vazio/ponteiro. Devolve erro com contexto se a leitura de uma linha ou a
// iteração falhar; o resultado é sempre uma lista não nil.
func scanHistoryRows(rows *sql.Rows) ([]models.HistoryItem, error) {
	out := []models.HistoryItem{}
	for rows.Next() {
		var item models.HistoryItem
		var hostValue sql.NullString
		var outputPath sql.NullString
		var sha sql.NullString
		if err := rows.Scan(&item.ID, &item.URL, &item.Title, &hostValue, &item.Thumbnail, &item.Date, &item.FormatID, &outputPath, &sha); err != nil {
			return nil, fmt.Errorf("ler histórico: %w", err)
		}
		if hostValue.Valid {
			item.Host = hostValue.String
		}
		if outputPath.Valid {
			item.OutputPath = &outputPath.String
		}
		if sha.Valid {
			item.Sha256Hash = &sha.String
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterar histórico: %w", err)
	}
	return out, nil
}

// ListHistoryHosts devolve os hosts distintos que aparecem no histórico, em
// ordem alfabética e sem os itens de host vazio. Alimenta o filtro de host na
// tela de histórico; o resultado é nil quando não há linhas (a interface trata
// como lista vazia).
func ListHistoryHosts(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`SELECT DISTINCT host FROM download_history WHERE host != '' ORDER BY host`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, nil
}

// ReplaceHistory substitui todo o histórico pelo conteúdo de items dentro de
// uma transação: primeiro DELETE FROM download_history e depois um INSERT por
// item. Se qualquer passo falhar, o defer tx.Rollback desfaz tudo e o
// histórico antigo fica intacto. É usado pela importação (ReplaceHistoryRaw).
func ReplaceHistory(db *sql.DB, items []models.HistoryItem) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM download_history`); err != nil {
		return err
	}
	for _, h := range items {
		if _, err := tx.Exec(`INSERT INTO download_history(id,url,title,host,thumbnail,date,format_id,output_path,sha256_hash) VALUES(?,?,?,?,?,?,?,?,?)`,
			h.ID, h.URL, h.Title, h.Host, h.Thumbnail, h.Date, h.FormatID, h.OutputPath, h.Sha256Hash); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpsertHistoryItem insere um item de histórico ou, se o id já existir,
// atualiza todos os campos dele (menos o próprio id) com os valores novos.
// É o que mantém o histórico sincronizado com o download que terminou.
func UpsertHistoryItem(db *sql.DB, h models.HistoryItem) error {
	_, err := db.Exec(`INSERT INTO download_history(id,url,title,host,thumbnail,date,format_id,output_path,sha256_hash) VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET url=excluded.url, title=excluded.title, host=excluded.host, thumbnail=excluded.thumbnail, date=excluded.date, format_id=excluded.format_id, output_path=excluded.output_path, sha256_hash=excluded.sha256_hash`,
		h.ID, h.URL, h.Title, h.Host, h.Thumbnail, h.Date, h.FormatID, h.OutputPath, h.Sha256Hash)
	return err
}

// DeleteHistoryItem remove uma linha do histórico pelo id. Não é erro apagar
// um id que não existe: o DELETE simplesmente não afeta linhas.
func DeleteHistoryItem(db *sql.DB, id string) error {
	_, err := db.Exec(`DELETE FROM download_history WHERE id=?`, id)
	return err
}

// ClearHistory esvazia toda a tabela download_history (o "limpar histórico"
// da interface). O índice FTS5 history_fts acompanha a tabela por trigger.
func ClearHistory(db *sql.DB) error {
	_, err := db.Exec(`DELETE FROM download_history`)
	return err
}

// ReplaceHistoryRaw recebe o corpo JSON de uma importação de histórico (um
// array de HistoryItem), decodifica e delega a ReplaceHistory, que mantém a
// operação atômica. JSON inválido devolve o erro do unmarshal sem tocar no banco.
func ReplaceHistoryRaw(db *sql.DB, raw json.RawMessage) error {
	var items []models.HistoryItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return err
	}
	return ReplaceHistory(db, items)
}

// UpsertHistoryItemRaw decodifica um único HistoryItem do JSON cru e chama
// UpsertHistoryItem; é o par de escrita em JSON usado pela rota de importação.
func UpsertHistoryItemRaw(db *sql.DB, raw json.RawMessage) error {
	var h models.HistoryItem
	if err := json.Unmarshal(raw, &h); err != nil {
		return err
	}
	return UpsertHistoryItem(db, h)
}
