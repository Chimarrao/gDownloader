package engine

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Save grava o item no SQLite compartilhado com o Rust.
// package_id não entra no UPDATE de propósito: o assign do pacote grava
// essa coluna por outro caminho e um snapshot de progresso não pode apagá-la.
func Save(ctx context.Context, database *sql.DB, item Item) error {
	_, err := database.ExecContext(ctx, `
		INSERT INTO downloads (
			id, url, provider, identity_key, filename, dest_path, size, bytes_downloaded,
			status, is_folder, max_retries, speed_limit_kib, parallel_parts, priority,
			created_at, started_at, completed_at, last_progress_at, pinned,
			auto_tor_on_limit, tor_required, error, error_kind, updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			url = excluded.url,
			provider = excluded.provider,
			identity_key = excluded.identity_key,
			filename = excluded.filename,
			dest_path = excluded.dest_path,
			size = excluded.size,
			bytes_downloaded = excluded.bytes_downloaded,
			status = excluded.status,
			is_folder = excluded.is_folder,
			max_retries = excluded.max_retries,
			speed_limit_kib = excluded.speed_limit_kib,
			parallel_parts = excluded.parallel_parts,
			priority = excluded.priority,
			started_at = excluded.started_at,
			completed_at = excluded.completed_at,
			last_progress_at = excluded.last_progress_at,
			pinned = excluded.pinned,
			auto_tor_on_limit = excluded.auto_tor_on_limit,
			tor_required = excluded.tor_required,
			error = excluded.error,
			error_kind = excluded.error_kind,
			updated_at = excluded.updated_at`,
		item.ID, item.URL, item.Provider, item.IdentityKey, item.Filename, item.DestPath,
		item.Size, item.BytesDownloaded, item.Status, boolInt(item.IsFolder), item.MaxRetries,
		item.SpeedLimitKib, item.ParallelParts, item.Priority, item.CreatedAt, item.StartedAt,
		item.CompletedAt, item.LastProgressAt, boolInt(item.Pinned), boolInt(item.AutoTorOnLimit),
		boolInt(item.TorRequired), item.Error, item.ErrorKind, time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("gravar download %s: %w", item.ID, err)
	}
	return nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// LogEntry é uma linha de download_events. Os nomes seguem o Rust, em snake_case.
type LogEntry struct {
	ID         int64  `json:"id"`
	DownloadID string `json:"download_id"`
	Kind       string `json:"kind"`
	Message    string `json:"message"`
	CreatedAt  int64  `json:"created_at"`
}

// Log devolve os últimos eventos de um download. Lista vazia se não houver.
func (s *Service) Log(id string) ([]LogEntry, error) {
	return listEvents(context.Background(), s.db, id, 80)
}

func DeleteItem(ctx context.Context, database *sql.DB, id string) error {
	if _, err := database.ExecContext(ctx, `DELETE FROM downloads WHERE id = ?`, id); err != nil {
		return fmt.Errorf("apagar download %s: %w", id, err)
	}
	return nil
}

func deleteFinished(ctx context.Context, database *sql.DB) error {
	_, err := database.ExecContext(ctx, `
		DELETE FROM downloads
		WHERE status = 'complete'
		   OR (status IN ('cancelled','error','corrupted','disk_full')
		       AND (bytes_downloaded = 0 OR (size > 0 AND bytes_downloaded >= size)))`)
	if err != nil {
		return fmt.Errorf("limpar downloads encerrados: %w", err)
	}
	return nil
}

func insertEvent(ctx context.Context, database *sql.DB, id, kind, message string) error {
	_, err := database.ExecContext(ctx,
		`INSERT INTO download_events (download_id, kind, message, created_at) VALUES (?, ?, ?, ?)`,
		id, kind, message, time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("gravar evento do download %s: %w", id, err)
	}
	return nil
}

func listEvents(ctx context.Context, database *sql.DB, id string, limit int) ([]LogEntry, error) {
	if limit < 1 || limit > 200 {
		limit = 80
	}
	rows, err := database.QueryContext(ctx, `
		SELECT id, download_id, kind, message, created_at
		FROM download_events
		WHERE download_id = ?
		ORDER BY created_at DESC, id DESC
		LIMIT ?`, id, limit)
	if err != nil {
		return nil, fmt.Errorf("listar eventos do download %s: %w", id, err)
	}
	defer rows.Close()
	out := []LogEntry{}
	for rows.Next() {
		var entry LogEntry
		if err := rows.Scan(&entry.ID, &entry.DownloadID, &entry.Kind, &entry.Message, &entry.CreatedAt); err != nil {
			return nil, fmt.Errorf("ler evento do download %s: %w", id, err)
		}
		out = append(out, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listar eventos do download %s: %w", id, err)
	}
	return out, nil
}
