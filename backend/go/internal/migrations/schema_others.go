package migrations

import "database/sql"

// migrationCreateFileCacheTable (versão 5) cria file_info_cache: o cache de
// /file-info por URL (provider, nome, tamanho, mime, se é pasta, filhos em
// JSON, datas de cache e verificação), com índice por cached_at.
func migrationCreateFileCacheTable(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS file_info_cache (
              url             TEXT PRIMARY KEY,
              provider_id     TEXT NOT NULL DEFAULT '',
              name            TEXT NOT NULL DEFAULT '',
              size            INTEGER NOT NULL DEFAULT 0,
              mime_type       TEXT,
              is_folder       INTEGER NOT NULL DEFAULT 0,
              children_json   TEXT,
              cached_at       INTEGER NOT NULL,
              last_checked_at INTEGER
          );
          CREATE INDEX IF NOT EXISTS idx_file_info_cache_cached_at ON file_info_cache(cached_at DESC);`)
	return err
}

// migrationAddFileCacheMediaColumns (versão 16) acrescenta em file_info_cache
// os campos de mídia que o cache não tinha: thumbnail_url, channel_name e
// channel_thumbnail_url.
func migrationAddFileCacheMediaColumns(db *sql.DB) error {
	if err := addColumnIfMissing(db, "file_info_cache", "thumbnail_url", "ALTER TABLE file_info_cache ADD COLUMN thumbnail_url TEXT"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "file_info_cache", "channel_name", "ALTER TABLE file_info_cache ADD COLUMN channel_name TEXT"); err != nil {
		return err
	}
	return addColumnIfMissing(db, "file_info_cache", "channel_thumbnail_url", "ALTER TABLE file_info_cache ADD COLUMN channel_thumbnail_url TEXT")
}

// migrationCreateResolvedDownloadLinkCache (versão 21) cria o cache de links
// diretos resolvidos por provider: chave composta (provider_id, source_url),
// URL direta, referer e as datas de criação, expiração e último uso, com
// índice pela expiração para limpar vencidos.
func migrationCreateResolvedDownloadLinkCache(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS resolved_download_link_cache (
              provider_id TEXT NOT NULL,
              source_url  TEXT NOT NULL,
              direct_url  TEXT NOT NULL,
              referer_url TEXT,
              created_at  INTEGER NOT NULL,
              expires_at  INTEGER NOT NULL,
              last_used_at INTEGER NOT NULL,
              PRIMARY KEY (provider_id, source_url)
          );
          CREATE INDEX IF NOT EXISTS idx_resolved_download_link_cache_expiry ON resolved_download_link_cache(expires_at);`)
	return err
}

// migrationCreateDirectHttpResumeTable (versão 6) cria direct_http_parts, o
// estado de retomada do download HTTP direto em partes: por download e parte,
// URL, ETag/Last-Modified do pedaço, intervalo start/end e bytes já baixados.
// É a tabela que permite ao Go continuar um download começado pelo Rust.
func migrationCreateDirectHttpResumeTable(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS direct_http_parts (
              download_key     TEXT NOT NULL,
              part_index       INTEGER NOT NULL,
              url              TEXT NOT NULL DEFAULT '',
              etag             TEXT,
              last_modified    TEXT,
              start_byte       INTEGER NOT NULL,
              end_byte         INTEGER NOT NULL,
              bytes_downloaded INTEGER NOT NULL DEFAULT 0,
              updated_at       INTEGER NOT NULL,
              PRIMARY KEY(download_key, part_index)
          );
          CREATE INDEX IF NOT EXISTS idx_direct_http_parts_updated_at ON direct_http_parts(updated_at DESC);`)
	return err
}

// migrationCreateStatsHourlyTable (versão 7) cria stats_hourly (registro
// histórico de downloads por URL com status, tamanho, retentativas e datas)
// e índices por url, provider, status e created_at para as estatísticas.
func migrationCreateStatsHourlyTable(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS stats_hourly (
              id          INTEGER PRIMARY KEY AUTOINCREMENT,
              url         TEXT NOT NULL,
              provider     TEXT NOT NULL DEFAULT '',
              status      TEXT NOT NULL DEFAULT 'pending',
              is_folder   INTEGER NOT NULL DEFAULT 0,
              size        INTEGER NOT NULL DEFAULT 0,
              downloaded   INTEGER NOT NULL DEFAULT 0,
              error       TEXT,
              retry_count INTEGER NOT NULL DEFAULT 0,
              created_at  INTEGER NOT NULL,
              updated_at  INTEGER NOT NULL
          );
          CREATE INDEX IF NOT EXISTS idx_stats_hourly_url ON stats_hourly(url);
          CREATE INDEX IF NOT EXISTS idx_stats_hourly_provider ON stats_hourly(provider);
          CREATE INDEX IF NOT EXISTS idx_stats_hourly_status ON stats_hourly(status);
          CREATE INDEX IF NOT EXISTS idx_stats_hourly_created_at ON stats_hourly(created_at DESC);`)
	return err
}

// migrationCreatePackagesTable (versão 9) cria packages (id, nome, cor,
// comentário, pasta destino opcional, prioridade, data de criação) com índice
// de prioridade, e acrescenta package_id em downloads ligando cada download a
// no máximo um pacote.
func migrationCreatePackagesTable(db *sql.DB) error {
	if _, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS packages (
              id              TEXT PRIMARY KEY,
              name            TEXT NOT NULL DEFAULT '',
              color           TEXT NOT NULL DEFAULT '#7c6fff',
              comment         TEXT,
              dest_dir_override TEXT,
              priority        INTEGER NOT NULL DEFAULT 0,
              created_at      INTEGER NOT NULL
          );
          CREATE INDEX IF NOT EXISTS idx_packages_priority ON packages(priority DESC, created_at DESC);`); err != nil {
		return err
	}
	return addColumnIfMissing(db, "downloads", "package_id", "ALTER TABLE downloads ADD COLUMN package_id TEXT")
}

// migrationCreateDownloadEventsTable (versão 11) cria download_events, o
// registro de eventos de cada download (tipo, mensagem, data) mostrado em
// /downloads/:id/events, com índice por download e data.
func migrationCreateDownloadEventsTable(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS download_events (
              id          INTEGER PRIMARY KEY AUTOINCREMENT,
              download_id TEXT NOT NULL,
              kind        TEXT NOT NULL DEFAULT '',
              message     TEXT NOT NULL DEFAULT '',
              created_at  INTEGER NOT NULL
          );
          CREATE INDEX IF NOT EXISTS idx_download_events_download_created ON download_events(download_id, created_at DESC);`)
	return err
}

// migrationCreateArchivePasswordsTable (versão 12) cria archive_passwords, a
// lista de senhas de arquivos compactados já usadas com sucesso (senha como
// chave, contagem de sucessos, último uso, origem), indexada por sucesso para
// tentar as mais úteis primeiro.
func migrationCreateArchivePasswordsTable(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS archive_passwords (
              password      TEXT PRIMARY KEY,
              success_count INTEGER NOT NULL DEFAULT 0,
              last_used_at  INTEGER,
              source        TEXT NOT NULL DEFAULT 'manual'
          );
          CREATE INDEX IF NOT EXISTS idx_archive_passwords_success ON archive_passwords(success_count DESC, last_used_at DESC);`)
	return err
}

// migrationCreateInterceptHistoryTable (versão 14) cria intercept_history, o
// registro do interceptador de downloads (proxy): id, url, nome do arquivo,
// mime, tamanho, status inicial "queued" e data, indexado por data para
// listar os mais recentes primeiro.
func migrationCreateInterceptHistoryTable(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS intercept_history (
              id         TEXT PRIMARY KEY,
              url        TEXT NOT NULL DEFAULT '',
              filename   TEXT NOT NULL DEFAULT '',
              mime_type  TEXT NOT NULL DEFAULT '',
              size       INTEGER NOT NULL DEFAULT 0,
              status     TEXT NOT NULL DEFAULT 'queued',
              created_at INTEGER NOT NULL
          );
          CREATE INDEX IF NOT EXISTS idx_intercept_history_created ON intercept_history(created_at DESC);`)
	return err
}

// migrationCreateTorrentsTable (versão 24, só do Go) cria torrents, o estado
// dos torrents baixados pelo motor Go: id, info_hash, nome, origem (source e
// source_kind, padrão "magnet"), pasta destino, tor_required, paused,
// selected file json, criação e quando foi removido, com índice por
// removed_at para filtrar os removidos.
func migrationCreateTorrentsTable(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS torrents (
              id                TEXT PRIMARY KEY,
              info_hash         TEXT NOT NULL DEFAULT '',
              name              TEXT NOT NULL DEFAULT '',
              source            TEXT NOT NULL,
              source_kind       TEXT NOT NULL DEFAULT 'magnet',
              dest_dir          TEXT NOT NULL,
              tor_required      INTEGER NOT NULL DEFAULT 0,
              paused            INTEGER NOT NULL DEFAULT 0,
              file_selection_json TEXT,
              created_at        INTEGER NOT NULL,
              removed_at        INTEGER
          );
          CREATE INDEX IF NOT EXISTS idx_torrents_removed_at ON torrents(removed_at);
        `)
	return err
}
