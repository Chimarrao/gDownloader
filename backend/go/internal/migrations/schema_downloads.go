package migrations

import "database/sql"

// migrationCreateCoreTables (versão 1) cria as duas tabelas base do app:
// downloads (um item da fila, com URL, provider, status, progresso, erro,
// captcha, prioridade e datas) e app_kv (estado chave/valor, incluindo as
// configurações públicas e seguras em JSON). É idempotente: IF NOT EXISTS.
func migrationCreateCoreTables(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS downloads (
              id                     TEXT PRIMARY KEY,
              url                    TEXT NOT NULL,
              provider               TEXT NOT NULL DEFAULT '',
              identity_key           TEXT NOT NULL DEFAULT '',
              filename               TEXT NOT NULL DEFAULT '',
              dest_path              TEXT NOT NULL DEFAULT '',
              size                   INTEGER NOT NULL DEFAULT 0,
              duration_secs          INTEGER,
              bytes_downloaded       INTEGER NOT NULL DEFAULT 0,
              status                 TEXT NOT NULL DEFAULT 'pending',
              is_folder              INTEGER NOT NULL DEFAULT 0,
              children_json          TEXT,
              max_retries            INTEGER NOT NULL DEFAULT 0,
              speed_limit_kib        INTEGER NOT NULL DEFAULT 0,
              parallel_parts         INTEGER NOT NULL DEFAULT 1,
              selected_children_json TEXT,
              error                  TEXT,
              error_kind             TEXT,
              retry_count            INTEGER NOT NULL DEFAULT 0,
              retry_at               INTEGER,
              captcha_type           TEXT,
              captcha_sitekey        TEXT,
              captcha_page_url       TEXT,
              captcha_token          TEXT,
              priority               INTEGER NOT NULL DEFAULT 0,
              created_at             INTEGER NOT NULL,
              started_at             INTEGER,
              completed_at           INTEGER,
              last_progress_at       INTEGER,
              network_route_json     TEXT,
              updated_at             INTEGER NOT NULL
          );
          CREATE TABLE IF NOT EXISTS app_kv (
              key                    TEXT PRIMARY KEY,
              value                  TEXT NOT NULL,
              updated_at             INTEGER NOT NULL
          );`)
	return err
}

// migrationEnsureDownloadColumns (versões 2 e 18) garante que um banco
// criado por versões antigas tenha todas as colunas de downloads que o
// código atual usa: cada item de cols é {nome da coluna, DDL do ADD COLUMN}.
// O DDL só roda quando a coluna falta. A versão 18 repete esta função para
// cobrir bancos que pularam a 2; como é idempotente, não há efeito duplo.
func migrationEnsureDownloadColumns(db *sql.DB) error {
	cols := [][2]string{
		{"is_folder", "ALTER TABLE downloads ADD COLUMN is_folder INTEGER NOT NULL DEFAULT 0"},
		{"children_json", "ALTER TABLE downloads ADD COLUMN children_json TEXT"},
		{"max_retries", "ALTER TABLE downloads ADD COLUMN max_retries INTEGER NOT NULL DEFAULT 0"},
		{"speed_limit_kib", "ALTER TABLE downloads ADD COLUMN speed_limit_kib INTEGER NOT NULL DEFAULT 0"},
		{"parallel_parts", "ALTER TABLE downloads ADD COLUMN parallel_parts INTEGER NOT NULL DEFAULT 1"},
		{"selected_children_json", "ALTER TABLE downloads ADD COLUMN selected_children_json TEXT"},
		{"expected_hash_json", "ALTER TABLE downloads ADD COLUMN expected_hash_json TEXT"},
		{"captcha_type", "ALTER TABLE downloads ADD COLUMN captcha_type TEXT"},
		{"captcha_sitekey", "ALTER TABLE downloads ADD COLUMN captcha_sitekey TEXT"},
		{"captcha_page_url", "ALTER TABLE downloads ADD COLUMN captcha_page_url TEXT"},
		{"captcha_token", "ALTER TABLE downloads ADD COLUMN captcha_token TEXT"},
		{"identity_key", "ALTER TABLE downloads ADD COLUMN identity_key TEXT NOT NULL DEFAULT ''"},
		{"priority", "ALTER TABLE downloads ADD COLUMN priority INTEGER NOT NULL DEFAULT 0"},
		{"started_at", "ALTER TABLE downloads ADD COLUMN started_at INTEGER"},
		{"completed_at", "ALTER TABLE downloads ADD COLUMN completed_at INTEGER"},
		{"last_progress_at", "ALTER TABLE downloads ADD COLUMN last_progress_at INTEGER"},
		{"network_route_json", "ALTER TABLE downloads ADD COLUMN network_route_json TEXT"},
		{"duration_secs", "ALTER TABLE downloads ADD COLUMN duration_secs INTEGER"},
	}
	for _, c := range cols {
		if err := addColumnIfMissing(db, "downloads", c[0], c[1]); err != nil {
			return err
		}
	}
	return nil
}

// migrationCreateDownloadIndexes (versão 3) cria os índices que a fila usa
// para listar e escolher downloads: por status e data de criação, por status
// e retry_at (retentativas agendadas), por provider+status e por identity_key
// (detecção de duplicados).
func migrationCreateDownloadIndexes(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE INDEX IF NOT EXISTS idx_downloads_status_created_at ON downloads(status, created_at DESC);
          CREATE INDEX IF NOT EXISTS idx_downloads_status_retry_at ON downloads(status, retry_at);
          CREATE INDEX IF NOT EXISTS idx_downloads_provider_status_created_at ON downloads(provider, status, created_at DESC);
          CREATE INDEX IF NOT EXISTS idx_downloads_identity_key ON downloads(identity_key);`)
	return err
}

// migrationAddDownloadPinnedColumn (versão 8) acrescenta a coluna pinned
// (0/1) em downloads: itens fixados pelo usuário ficam no topo da fila.
func migrationAddDownloadPinnedColumn(db *sql.DB) error {
	return addColumnIfMissing(db, "downloads", "pinned", "ALTER TABLE downloads ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0")
}

// migrationAddDownloadErrorKind (versão 22) acrescenta error_kind em
// downloads, que classifica o erro (rede, rate limit, integridade...) para a
// política de retentativa saber se pode tentar de novo.
func migrationAddDownloadErrorKind(db *sql.DB) error {
	return addColumnIfMissing(db, "downloads", "error_kind", "ALTER TABLE downloads ADD COLUMN error_kind TEXT")
}

// migrationAddDownloadNetworkRoute (versão 15) acrescenta network_route_json
// em downloads: a rota de rede escolhida para o arquivo (ex.: Tor isolado)
// gravada em JSON.
func migrationAddDownloadNetworkRoute(db *sql.DB) error {
	return addColumnIfMissing(db, "downloads", "network_route_json", "ALTER TABLE downloads ADD COLUMN network_route_json TEXT")
}

// migrationAddDownloadAutoTorOnLimit (versão 17) acrescenta
// auto_tor_on_limit (0/1): o item aceita passar para a rota Tor quando o site
// devolve rate limit.
func migrationAddDownloadAutoTorOnLimit(db *sql.DB) error {
	return addColumnIfMissing(db, "downloads", "auto_tor_on_limit", "ALTER TABLE downloads ADD COLUMN auto_tor_on_limit INTEGER NOT NULL DEFAULT 0")
}

// migrationAddDownloadTorRequired (versão 23) acrescenta tor_required (0/1):
// o item só pode baixar usando a rota Tor aberta pelo usuário.
func migrationAddDownloadTorRequired(db *sql.DB) error {
	return addColumnIfMissing(db, "downloads", "tor_required", "ALTER TABLE downloads ADD COLUMN tor_required INTEGER NOT NULL DEFAULT 0")
}

// migrationAddMediaDurationColumns (versão 19) acrescenta duration_secs em
// downloads (duração de vídeo/áudio) e em file_info_cache (o cache também
// guarda a duração do que listou).
func migrationAddMediaDurationColumns(db *sql.DB) error {
	if err := addColumnIfMissing(db, "downloads", "duration_secs", "ALTER TABLE downloads ADD COLUMN duration_secs INTEGER"); err != nil {
		return err
	}
	return addColumnIfMissing(db, "file_info_cache", "duration_secs", "ALTER TABLE file_info_cache ADD COLUMN duration_secs INTEGER")
}

// migrationAddDownloadThumbnailColumns (versão 20) acrescenta em downloads as
// colunas de miniatura e canal do YouTube: thumbnail_url, channel_name,
// channel_thumbnail_url e thumbnail_data (a imagem em base64/bytes).
func migrationAddDownloadThumbnailColumns(db *sql.DB) error {
	if err := addColumnIfMissing(db, "downloads", "thumbnail_url", "ALTER TABLE downloads ADD COLUMN thumbnail_url TEXT"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "downloads", "channel_name", "ALTER TABLE downloads ADD COLUMN channel_name TEXT"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "downloads", "channel_thumbnail_url", "ALTER TABLE downloads ADD COLUMN channel_thumbnail_url TEXT"); err != nil {
		return err
	}
	return addColumnIfMissing(db, "downloads", "thumbnail_data", "ALTER TABLE downloads ADD COLUMN thumbnail_data TEXT")
}
