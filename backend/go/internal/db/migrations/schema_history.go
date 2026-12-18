package migrations

import "database/sql"

// migrationCreateHistoryTable (versão 4) cria download_history (itens já
// baixados: id, url, title, thumbnail, date em texto, format_id, output_path,
// updated_at) e o índice por data para listar o histórico mais recente
// primeiro.
func migrationCreateHistoryTable(db *sql.DB) error {
	_, err := db.Exec(`
          CREATE TABLE IF NOT EXISTS download_history (
              id          TEXT PRIMARY KEY,
              url         TEXT NOT NULL DEFAULT '',
              title       TEXT NOT NULL DEFAULT '',
              thumbnail   TEXT NOT NULL DEFAULT '',
              date        TEXT NOT NULL DEFAULT '',
              format_id   TEXT NOT NULL DEFAULT '',
              output_path TEXT,
              updated_at  INTEGER NOT NULL DEFAULT 0
          );
          CREATE INDEX IF NOT EXISTS idx_download_history_date ON download_history(date DESC, updated_at DESC);`)
	return err
}

// migrationAddHistoryHashColumns (versão 10) acrescenta sha256_hash em
// download_history (para detectar "já baixado" pelo conteúdo) e cria o índice
// por esse hash.
func migrationAddHistoryHashColumns(db *sql.DB) error {
	if err := addColumnIfMissing(db, "download_history", "sha256_hash", "ALTER TABLE download_history ADD COLUMN sha256_hash TEXT"); err != nil {
		return err
	}
	_, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_download_history_sha256 ON download_history(sha256_hash);`)
	return err
}

// migrationCreateHistoryFts (versão 13) prepara a busca de texto no
// histórico: acrescenta a coluna host (usada como filtro), recria a tabela
// virtual FTS5 history_fts (colunas filename, url, host) e instala triggers
// que espelham INSERT/DELETE/UPDATE de download_history nela (filename recebe
// o title). Os DROP no início removem versões antigas de triggers/tabela
// antes de recriar, para a migração poder ser repetida; o índice em host
// acelera o filtro por site.
func migrationCreateHistoryFts(db *sql.DB) error {
	if err := addColumnIfMissing(db, "download_history", "host", "ALTER TABLE download_history ADD COLUMN host TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	_, err := db.Exec(`
          DROP TRIGGER IF EXISTS download_history_ai;
          DROP TRIGGER IF EXISTS download_history_ad;
          DROP TRIGGER IF EXISTS download_history_au;
          DROP TABLE IF EXISTS history_fts;
          CREATE INDEX IF NOT EXISTS idx_download_history_host ON download_history(host);
          CREATE VIRTUAL TABLE IF NOT EXISTS history_fts USING fts5(filename, url, host);
          CREATE TRIGGER IF NOT EXISTS download_history_ai AFTER INSERT ON download_history BEGIN
              INSERT INTO history_fts(rowid, filename, url, host) VALUES (new.rowid, new.title, new.url, new.host);
          END;
          CREATE TRIGGER IF NOT EXISTS download_history_ad AFTER DELETE ON download_history BEGIN
              DELETE FROM history_fts WHERE rowid = old.rowid;
          END;
          CREATE TRIGGER IF NOT EXISTS download_history_au AFTER UPDATE ON download_history BEGIN
              DELETE FROM history_fts WHERE rowid = old.rowid;
              INSERT INTO history_fts(rowid, filename, url, host) VALUES (new.rowid, new.title, new.url, new.host);
          END;`)
	return err
}
