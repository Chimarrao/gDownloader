package engine

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// saveDownloadSQL insere o download completo e, quando o id já existe, atualiza
// todos os campos que o motor Go controla; package_id e request_headers ficam
// de fora do UPDATE de propósito para um snapshot de progresso não apagá-los.
const saveDownloadSQL = `
		INSERT INTO downloads (
			id, url, provider, identity_key, filename, dest_path, size, bytes_downloaded,
			status, is_folder, children_json, max_retries, speed_limit_kib, parallel_parts,
			selected_children_json, expected_hash_json, error, retry_count, retry_at,
			captcha_type, captcha_sitekey, captcha_page_url, captcha_token, priority,
			created_at, started_at, completed_at, last_progress_at, pinned, network_route_json,
			auto_tor_on_limit, duration_secs, thumbnail_url, thumbnail_data, channel_name,
			channel_thumbnail_url, updated_at, error_kind, tor_required
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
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
			children_json = excluded.children_json,
			max_retries = excluded.max_retries,
			speed_limit_kib = excluded.speed_limit_kib,
			parallel_parts = excluded.parallel_parts,
			selected_children_json = excluded.selected_children_json,
			expected_hash_json = excluded.expected_hash_json,
			error = excluded.error,
			error_kind = excluded.error_kind,
			retry_count = excluded.retry_count,
			retry_at = excluded.retry_at,
			captcha_type = excluded.captcha_type,
			captcha_sitekey = excluded.captcha_sitekey,
			captcha_page_url = excluded.captcha_page_url,
			captcha_token = excluded.captcha_token,
			priority = excluded.priority,
			started_at = excluded.started_at,
			completed_at = excluded.completed_at,
			last_progress_at = excluded.last_progress_at,
			pinned = excluded.pinned,
			network_route_json = excluded.network_route_json,
			auto_tor_on_limit = excluded.auto_tor_on_limit,
			tor_required = excluded.tor_required,
			duration_secs = excluded.duration_secs,
			thumbnail_url = excluded.thumbnail_url,
			thumbnail_data = excluded.thumbnail_data,
			channel_name = excluded.channel_name,
			channel_thumbnail_url = excluded.channel_thumbnail_url,
			updated_at = excluded.updated_at`

// Save grava o item no SQLite compartilhado com o Rust.
// package_id não entra no UPDATE de propósito: o assign do pacote grava
// essa coluna por outro caminho e um snapshot de progresso não pode apagá-la.
// request_headers também fica só na memória: o Rust não tem coluna para ele.
func Save(ctx context.Context, database *sql.DB, item Item) error {
	children, selected, hash, route, err := encodeSaveFields(item)
	if err != nil {
		return err
	}
	_, err = database.ExecContext(ctx, saveDownloadSQL,
		item.ID, item.URL, item.Provider, item.IdentityKey, item.Filename, item.DestPath,
		item.Size, item.BytesDownloaded, item.Status, boolInt(item.IsFolder), children,
		item.MaxRetries, item.SpeedLimitKib, item.ParallelParts, selected, hash, item.Error,
		item.RetryCount, item.RetryAt, item.CaptchaType, item.CaptchaSiteKey, item.CaptchaPageURL,
		item.CaptchaToken, item.Priority, item.CreatedAt, item.StartedAt, item.CompletedAt,
		item.LastProgressAt, boolInt(item.Pinned), route, boolInt(item.AutoTorOnLimit),
		item.DurationSecs, item.ThumbnailURL, item.ThumbnailData, item.ChannelName,
		item.ChannelThumbnailURL, time.Now().Unix(), item.ErrorKind, boolInt(item.TorRequired),
	)
	if err != nil {
		return fmt.Errorf("gravar download %s: %w", item.ID, err)
	}
	return nil
}

// encodeSaveFields serializa os quatro campos JSON do download (filhos, seleção,
// hash e rota) para texto ou NULL; falha identifica o campo e o download.
func encodeSaveFields(item Item) (children, selected, hash, route any, err error) {
	if children, err = encodeJSON(item.Children); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("gravar filhos do download %s: %w", item.ID, err)
	}
	if selected, err = encodeJSON(item.SelectedChildren); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("gravar seleção do download %s: %w", item.ID, err)
	}
	if hash, err = encodeJSON(item.ExpectedHash); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("gravar hash do download %s: %w", item.ID, err)
	}
	if route, err = encodeJSON(item.NetworkRoute); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("gravar rota do download %s: %w", item.ID, err)
	}
	return children, selected, hash, route, nil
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

// DeleteItem remove definitivamente a linha do download no SQLite pelo id,
// sem tocar nos arquivos do disco; usado após tirar o item da fila em memória.
func DeleteItem(ctx context.Context, database *sql.DB, id string) error {
	if _, err := database.ExecContext(ctx, `DELETE FROM downloads WHERE id = ?`, id); err != nil {
		return fmt.Errorf("apagar download %s: %w", id, err)
	}
	return nil
}

// deleteFinished limpa do banco os downloads complete e os estados terminais
// (cancelled, error, corrupted, disk_full) sem progresso retomável: bytes
// baixados zero ou arquivo já inteiro em disco.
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

// insertEvent registra uma linha em download_events com o tipo, mensagem e
// horário atual; erro inclui o id do download para facilitar o diagnóstico.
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

// listEvents consulta até limit eventos do download em ordem decrescente de
// created_at e id; límites fora de 1..200 viram 80 como na rota do Rust.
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
