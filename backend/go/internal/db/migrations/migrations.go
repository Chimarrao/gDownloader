package migrations

import (
	"database/sql"
	"fmt"
)

// Migration é uma migração do banco: Version (número crescente, usado como
// chave em schema_migrations), Name (rótulo gravado junto) e Apply (a função
// que executa o SQL). A ordem da lista Migrations é a ordem de execução.
type Migration struct {
	Version int64
	Name    string
	Apply   func(*sql.DB) error
}

// Migrations é a lista ordenada de todas as migrações. As de 1 a 23 mantêm
// exatamente os mesmos números e nomes do Rust (o controle fica na mesma
// tabela, então cada lado reconhece o que o outro já aplicou). A 24
// (torrents) é só do Go.
var Migrations = []Migration{
	{1, "create_core_tables", migrationCreateCoreTables},
	{2, "ensure_download_columns", migrationEnsureDownloadColumns},
	{3, "create_download_indexes", migrationCreateDownloadIndexes},
	{4, "create_history_table", migrationCreateHistoryTable},
	{5, "create_file_cache_table", migrationCreateFileCacheTable},
	{6, "create_direct_http_resume_table", migrationCreateDirectHttpResumeTable},
	{7, "create_stats_hourly_table", migrationCreateStatsHourlyTable},
	{8, "add_download_pinned_column", migrationAddDownloadPinnedColumn},
	{9, "create_packages_table", migrationCreatePackagesTable},
	{10, "add_history_hash_columns", migrationAddHistoryHashColumns},
	{11, "create_download_events_table", migrationCreateDownloadEventsTable},
	{12, "create_archive_passwords_table", migrationCreateArchivePasswordsTable},
	{13, "create_history_fts", migrationCreateHistoryFts},
	{14, "create_intercept_history_table", migrationCreateInterceptHistoryTable},
	{15, "add_download_network_route", migrationAddDownloadNetworkRoute},
	{16, "add_file_cache_media_columns", migrationAddFileCacheMediaColumns},
	{17, "add_download_auto_tor_on_limit", migrationAddDownloadAutoTorOnLimit},
	{18, "reensure_download_columns", migrationEnsureDownloadColumns},
	{19, "add_media_duration_columns", migrationAddMediaDurationColumns},
	{20, "add_download_thumbnail_columns", migrationAddDownloadThumbnailColumns},
	{21, "create_resolved_download_link_cache", migrationCreateResolvedDownloadLinkCache},
	{22, "add_download_error_kind", migrationAddDownloadErrorKind},
	{23, "add_download_tor_required", migrationAddDownloadTorRequired},
	// A partir daqui os números só existem no Go (torrents é feature exclusiva
	// do Go); o Rust nunca aplica nem precisa saber destes.
	{24, "create_torrents_table", migrationCreateTorrentsTable},
}

// columnExists pergunta ao SQLite (PRAGMA table_info) se a coluna existe na
// tabela. Lê todas as linhas (cid, name, type, notnull, dflt_value, pk) e
// devolve true no primeiro nome igual; erro de consulta ou de Scan sobe para
// quem chama. Usado antes de ALTER TABLE ADD COLUMN, que falha se repetido.
func columnExists(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var cid int
	var name, typ string
	var notnull, pk int
	var dflt sql.NullString
	for rows.Next() {
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, nil
}

// addColumnIfMissing executa o DDL (ALTER TABLE ... ADD COLUMN) só quando a
// coluna ainda não existe, mantendo a migração idempotente. Erro ao checar a
// coluna é devolvido sem executar o DDL; erro do próprio ALTER também sobe.
func addColumnIfMissing(db *sql.DB, table, column, ddl string) error {
	exists, err := columnExists(db, table, column)
	if err != nil {
		return err
	}
	if !exists {
		_, err = db.Exec(ddl)
		return err
	}
	return nil
}

// Run aplica todas as migrações ainda não registradas em schema_migrations,
// na ordem de Migrations. A tabela de controle é a MESMA que o Rust usa
// (version, name, applied_at), então os dois backends reconhecem o que o outro
// já aplicou. Cria a tabela se não existir; para cada versão já gravada, pula.
// Falha numa migração devolve erro com versão e nome ("migration %d %s: %w") e
// NÃO grava o registro, para ela ser tentada de novo na próxima partida. Por
// não ser transacional entre migrações, uma versão pode ficar aplicada sem
// registro se o INSERT final falhar; os IF NOT EXISTS tornam a nova tentativa
// segura. Bancos antigos que têm as linhas gravadas por engano na tabela
// legacy_config_migrations continuam funcionando: as migrações são idempotentes
// e rodam de novo para preencher schema_migrations, sem apagar nada.
func Run(db *sql.DB) error {
	// Garante tabela de controle de migrações (mesmo DDL do Rust)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL)`); err != nil {
		return err
	}
	for _, m := range Migrations {
		var exists int
		err := db.QueryRow(`SELECT 1 FROM schema_migrations WHERE version=?`, m.Version).Scan(&exists)
		if err == nil {
			continue // já aplicada
		}
		if err := m.Apply(db); err != nil {
			return fmt.Errorf("migration %d %s: %w", m.Version, m.Name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version,name,applied_at) VALUES(?,?,strftime('%s','now'))`, m.Version, m.Name); err != nil {
			return err
		}
	}
	return nil
}
