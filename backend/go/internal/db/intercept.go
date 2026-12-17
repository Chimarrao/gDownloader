package db

import (
	"database/sql"
	"strings"
)

// InsertInterceptHistory grava uma captura do interceptador na tabela
// intercept_history. Size e createdAt chegam como uint64 e são convertidos
// para int64 porque o SQLite não guarda inteiro sem sinal; o chamador deve
// passar createdAt em segundos Unix.
func InsertInterceptHistory(db *sql.DB, id, url, filename, mimeType string, size uint64, status string, createdAt uint64) error {
	_, err := db.Exec(`INSERT INTO intercept_history (id, url, filename, mime_type, size, status, created_at) VALUES (?,?,?,?,?,?,?)`, id, url, filename, mimeType, int64(size), status, int64(createdAt))
	return err
}

// ListInterceptHistory devolve as últimas capturas do interceptador, da mais
// nova para a mais antiga, limitadas a 'limit' linhas. Monta mapas com as
// chaves em camelCase (mimeType, createdAt) que a interface espera; a tabela
// ausente vira lista vazia sem erro e o retorno nunca é nil.
func ListInterceptHistory(db *sql.DB, limit int) ([]map[string]interface{}, error) {
	rows, err := db.Query(`SELECT id, url, filename, mime_type, size, status, created_at FROM intercept_history ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return []map[string]interface{}{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var id, url, filename, mimeType, status string
		var size, createdAt int64
		if err := rows.Scan(&id, &url, &filename, &mimeType, &size, &status, &createdAt); err != nil {
			return nil, err
		}
		out = append(out, map[string]interface{}{
			"id": id, "url": url, "filename": filename, "mimeType": mimeType, "size": size, "status": status, "createdAt": uint64(createdAt),
		})
	}
	if out == nil {
		out = []map[string]interface{}{}
	}
	return out, nil
}
