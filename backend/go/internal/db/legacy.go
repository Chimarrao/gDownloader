package db

import (
	"database/sql"
	"strings"

	"gdownloader-go/internal/models"
)

// LoadLegacyMigrations lê a tabela legacy_config_migrations em ordem de
// versão, que registra quais migrações de configuração do app antigo já foram
// aplicadas. Em bancos anteriores à migração 1 a tabela não existe: nesse caso
// devolve lista vazia sem erro, e o chamador entende que nada foi migrado.
func LoadLegacyMigrations(db *sql.DB) ([]models.LegacyConfigMigration, error) {
	rows, err := db.Query(`SELECT version, name, applied_at FROM legacy_config_migrations ORDER BY version`)
	if err != nil {
		// Tabela pode não existir em DBs antigos antes da migração 1
		if strings.Contains(err.Error(), "no such table") {
			return []models.LegacyConfigMigration{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	var out []models.LegacyConfigMigration
	for rows.Next() {
		var m models.LegacyConfigMigration
		if err := rows.Scan(&m.Version, &m.Name, &m.AppliedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// MarkLegacyMigration registra que a migração de configuração 'version' foi
// aplicada. É idempotente (ON CONFLICT DO NOTHING): chamar de novo para a
// mesma versão não altera a data nem devolve erro, e applied_at é preenchido
// pelo relógio do SQLite.
func MarkLegacyMigration(db *sql.DB, version int64, name string) error {
	_, err := db.Exec(`INSERT INTO legacy_config_migrations(version,name,applied_at) VALUES(?,?,strftime('%s','now')) ON CONFLICT(version) DO NOTHING`, version, name)
	return err
}
