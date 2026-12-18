package db

import (
	"database/sql"
	"encoding/json"
	"sort"

	"gdownloader-go/internal/models"
)

// legacyMigrationsKey é a chave de app_kv onde o Rust guarda a lista JSON das
// migrações de CONFIGURAÇÃO da interface já aplicadas. Não confundir com a
// tabela schema_migrations, que controla o esquema do banco.
const legacyMigrationsKey = "legacy_config_migrations"

// LoadLegacyMigrations lê a lista JSON de migrações de configuração antigas
// da chave legacy_config_migrations em app_kv, em ordem de versão. Quando a
// chave não existe (banco novo ou criado pelo Rust sem migrações de config),
// devolve lista vazia sem erro. JSON inválido sobe como erro para o chamador.
func LoadLegacyMigrations(db *sql.DB) ([]models.LegacyConfigMigration, error) {
	raw, found, err := KV(db, legacyMigrationsKey)
	if err != nil {
		return nil, err
	}
	if !found || raw == "" {
		return []models.LegacyConfigMigration{}, nil
	}
	var items []models.LegacyConfigMigration
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, err
	}
	if items == nil {
		items = []models.LegacyConfigMigration{}
	}
	return items, nil
}

// MarkLegacyMigration registra que a migração de configuração 'version' foi
// aplicada, gravando a lista JSON de volta em app_kv como o Rust faz. É
// idempotente: se a versão já existe, não altera nada. A lista é ordenada por
// versão antes de gravar, e applied_at é o segundo Unix atual.
func MarkLegacyMigration(db *sql.DB, version int64, name string) error {
	current, err := LoadLegacyMigrations(db)
	if err != nil {
		return err
	}
	for _, item := range current {
		if item.Version == version {
			return nil
		}
	}
	current = append(current, models.LegacyConfigMigration{
		Version:   version,
		Name:      name,
		AppliedAt: uint64(nowSecs()),
	})
	sort.Slice(current, func(i, j int) bool {
		return current[i].Version < current[j].Version
	})
	encoded, err := json.Marshal(current)
	if err != nil {
		return err
	}
	return SetKV(db, legacyMigrationsKey, string(encoded))
}
