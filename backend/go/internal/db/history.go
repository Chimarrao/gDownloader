// Package db concentra o acesso ao SQLite compartilhado com o Rust.
package db

import (
	"database/sql"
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
func SearchHistory(database *sql.DB, q, host, from, to *string, page, pageSize int) ([]models.HistoryItem, error) {
	if page < 0 {
		page = 0
	}
	if pageSize < 1 {
		pageSize = 80
	}
	if pageSize > 200 {
		pageSize = 200
	}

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

	query := fmt.Sprintf(`SELECT h.id, h.url, h.title, h.host, h.thumbnail, h.date, h.format_id, h.output_path, h.sha256_hash FROM %s`, fromClause)
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY h.date DESC, h.updated_at DESC LIMIT ? OFFSET ?"
	args = append(args, pageSize, page*pageSize)

	rows, err := database.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("buscar histórico: %w", err)
	}
	defer rows.Close()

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
