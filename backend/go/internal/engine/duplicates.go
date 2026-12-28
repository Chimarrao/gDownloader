package engine

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// DuplicateDownload é um item de um grupo de duplicados: o mesmo arquivo baixado mais de uma vez
// (mesma identidade na fila) ou com o mesmo SHA-256 no histórico. Os nomes dos campos são os do
// Rust (camelCase) porque a tela de duplicados já os lê assim.
type DuplicateDownload struct {
	ID          string  `json:"id"`
	Filename    string  `json:"filename"`
	URL         string  `json:"url"`
	Provider    string  `json:"provider"`
	Path        string  `json:"path"`
	Status      string  `json:"status"`
	CompletedAt *uint64 `json:"completedAt"`
	IdentityKey *string `json:"identityKey"`
	SHA256Hash  *string `json:"sha256Hash"`
}

// DuplicateGroup reúne os itens repetidos: kind "identity_key" (fila) ou "sha256" (histórico).
type DuplicateGroup struct {
	Kind  string              `json:"kind"`
	Key   string              `json:"key"`
	Items []DuplicateDownload `json:"items"`
}

// Duplicates lê do banco os grupos de repetidos: primeiro os da fila pela chave de identidade
// (mais de um item), depois os do histórico pelo SHA-256. Lê o SQLite e não a memória, porque o
// histórico não está na fila.
func (s *Service) Duplicates() ([]DuplicateGroup, error) {
	groups := []DuplicateGroup{}
	keys, err := repeatedKeys(s.db,
		`SELECT identity_key FROM downloads WHERE identity_key != '' GROUP BY identity_key HAVING COUNT(*) > 1`)
	if err != nil {
		return nil, fmt.Errorf("buscar duplicatas: %w", err)
	}
	for _, key := range keys {
		items, err := queueDuplicates(s.db, key)
		if err != nil {
			return nil, fmt.Errorf("buscar duplicatas: %w", err)
		}
		if len(items) > 1 {
			groups = append(groups, DuplicateGroup{Kind: "identity_key", Key: key, Items: items})
		}
	}
	hashes, err := repeatedKeys(s.db,
		`SELECT sha256_hash FROM download_history WHERE sha256_hash IS NOT NULL AND sha256_hash != '' GROUP BY sha256_hash HAVING COUNT(*) > 1`)
	if err != nil {
		return nil, fmt.Errorf("buscar duplicatas: %w", err)
	}
	for _, key := range hashes {
		items, err := historyDuplicates(s.db, key)
		if err != nil {
			return nil, fmt.Errorf("buscar duplicatas: %w", err)
		}
		if len(items) > 1 {
			groups = append(groups, DuplicateGroup{Kind: "sha256", Key: key, Items: items})
		}
	}
	return groups, nil
}

// repeatedKeys roda uma consulta que devolve uma coluna de texto e junta os valores.
func repeatedKeys(database *sql.DB, query string) ([]string, error) {
	rows, err := database.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

// queueDuplicates lista os downloads da fila com a mesma identidade, o mais recente primeiro.
func queueDuplicates(database *sql.DB, identity string) ([]DuplicateDownload, error) {
	return queueDuplicatesWhere(database, "identity_key = ?", "completed_at DESC, created_at DESC", identity)
}

// queueDuplicatesWhere lê downloads do banco no formato de duplicado, com a condição e a ordem dadas.
func queueDuplicatesWhere(database *sql.DB, condition, order string, args ...any) ([]DuplicateDownload, error) {
	rows, err := database.Query(`SELECT id, filename, url, provider, dest_path, status, completed_at, identity_key, expected_hash_json
		FROM downloads WHERE `+condition+` ORDER BY `+order, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []DuplicateDownload
	for rows.Next() {
		var item DuplicateDownload
		var completed sql.NullInt64
		var identityKey, hashJSON sql.NullString
		if err := rows.Scan(&item.ID, &item.Filename, &item.URL, &item.Provider, &item.Path, &item.Status, &completed, &identityKey, &hashJSON); err != nil {
			return nil, err
		}
		if completed.Valid {
			value := uint64(completed.Int64)
			item.CompletedAt = &value
		}
		if identityKey.Valid {
			item.IdentityKey = &identityKey.String
		}
		item.SHA256Hash = sha256FromExpected(hashJSON.String)
		items = append(items, item)
	}
	return items, rows.Err()
}

// historyDuplicates lista as linhas do histórico com o mesmo SHA-256, a mais recente primeiro.
func historyDuplicates(database *sql.DB, hash string) ([]DuplicateDownload, error) {
	rows, err := database.Query(`SELECT id, title, url, output_path, sha256_hash
		FROM download_history WHERE sha256_hash = ? ORDER BY date DESC, updated_at DESC`, hash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []DuplicateDownload
	for rows.Next() {
		var item DuplicateDownload
		var path, sum sql.NullString
		if err := rows.Scan(&item.ID, &item.Filename, &item.URL, &path, &sum); err != nil {
			return nil, err
		}
		item.Provider, item.Path, item.Status = "history", path.String, "complete"
		if sum.Valid {
			item.SHA256Hash = &sum.String
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// sha256FromExpected lê o SHA-256 esperado guardado em expected_hash_json ({"algorithm","value"}).
// nil se não há hash ou se o algoritmo é outro.
func sha256FromExpected(raw string) *string {
	if strings.TrimSpace(raw) == "" || raw == "null" {
		return nil
	}
	var expected struct {
		Algorithm string `json:"algorithm"`
		Value     string `json:"value"`
	}
	if json.Unmarshal([]byte(raw), &expected) != nil || !strings.EqualFold(expected.Algorithm, "sha256") || expected.Value == "" {
		return nil
	}
	return &expected.Value
}
