// Package archivepasswords guarda as senhas que o extrator já testou.
// Existe separado do download porque a UI e o auto-extract leem essa lista
// pelo HTTP, e o Rust não precisa mais ser dono dela.
package archivepasswords

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gdownloader-go/internal/models"
)

// List devolve as senhas mais usadas primeiro, no máximo `limit` (teto 500,
// igual ao Rust).
func List(ctx context.Context, database *sql.DB, limit int) ([]models.ArchivePassword, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := database.QueryContext(ctx, `
		SELECT password, success_count, last_used_at, source
		FROM archive_passwords
		ORDER BY success_count DESC, COALESCE(last_used_at, 0) DESC, password ASC
		LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("listar senhas: %w", err)
	}
	defer rows.Close()

	items := []models.ArchivePassword{}
	for rows.Next() {
		var item models.ArchivePassword
		var lastUsed sql.NullInt64
		if err := rows.Scan(&item.Password, &item.SuccessCount, &lastUsed, &item.Source); err != nil {
			return nil, fmt.Errorf("ler senha: %w", err)
		}
		if lastUsed.Valid {
			value := uint64(lastUsed.Int64)
			item.LastUsedAt = &value
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterar senhas: %w", err)
	}
	return items, nil
}

// Add grava uma senha nova. Senha vazia não faz nada. Se ela já existe e a
// origem antiga é "auto", a origem não é rebaixada para "manual".
func Add(ctx context.Context, database *sql.DB, password, source string) error {
	normalized := strings.TrimSpace(password)
	if normalized == "" {
		return nil
	}
	if source == "" {
		source = "manual"
	}
	_, err := database.ExecContext(ctx, `
		INSERT INTO archive_passwords (password, success_count, last_used_at, source)
		VALUES (?, 0, NULL, ?)
		ON CONFLICT(password) DO UPDATE SET
			source = CASE
				WHEN archive_passwords.source = 'auto' THEN archive_passwords.source
				ELSE excluded.source
			END`, normalized, source)
	if err != nil {
		return fmt.Errorf("salvar senha: %w", err)
	}
	return nil
}

// RecordSuccess marca que a senha abriu um arquivo. Soma 1 no contador.
func RecordSuccess(ctx context.Context, database *sql.DB, password, source string) error {
	normalized := strings.TrimSpace(password)
	if normalized == "" {
		return nil
	}
	if source == "" {
		source = "auto"
	}
	_, err := database.ExecContext(ctx, `
		INSERT INTO archive_passwords (password, success_count, last_used_at, source)
		VALUES (?, 1, ?, ?)
		ON CONFLICT(password) DO UPDATE SET
			success_count = archive_passwords.success_count + 1,
			last_used_at = excluded.last_used_at,
			source = excluded.source`, normalized, time.Now().Unix(), source)
	if err != nil {
		return fmt.Errorf("registrar senha: %w", err)
	}
	return nil
}

// Forget apaga a senha. Não é erro se ela não existia.
func Forget(ctx context.Context, database *sql.DB, password string) error {
	if _, err := database.ExecContext(ctx, `DELETE FROM archive_passwords WHERE password = ?`, password); err != nil {
		return fmt.Errorf("esquecer senha: %w", err)
	}
	return nil
}
