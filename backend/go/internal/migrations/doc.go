// Package migrations cria e atualiza as tabelas do SQLite compartilhado com
// o Rust. As migrações são idempotentes (CREATE TABLE/INDEX IF NOT EXISTS e
// ADD COLUMN só quando a coluna falta), então podem rodar a cada partida.
//
// O controle fica na tabela legacy_config_migrations (version, name,
// applied_at): Run percorre Migrations em ordem, pula a versão já gravada e,
// ao aplicar uma nova, grava a linha depois do sucesso. As versões 1..23
// existem também no Rust (mesmos números e nomes, para os dois backends
// aceitarem o mesmo banco); a 24 em diante é só do Go (torrents).
//
// Arquivos:
//   - migrations.go        tipo Migration, lista Migrations, auxiliares de
//     coluna e o Run que executa tudo
//   - schema_downloads.go  tabela downloads, colunas novas e índices
//   - schema_history.go    histórico de downloads e a busca FTS5
//   - schema_others.go     cache de file-info, pacotes, eventos, torrents...
package migrations
