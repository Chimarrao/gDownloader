// Package db concentra o acesso ao SQLite compartilhado com o Rust.
//
// Ele é a camada de "modelo" do backend Go: os handlers (internal/tools/config,
// internal/db/history, internal/providers...) chamam funções daqui em vez de
// escrever SQL. O banco é o mesmo arquivo usado pelo backend Rust
// (backend/database/gdownloader.db) em modo WAL, então o esquema criado por
// internal/db/migrations precisa continuar aceito pelos dois lados.
//
// Arquivos:
//   - open.go      abre o arquivo e ajusta os PRAGMAs (WAL, foreign_keys...)
//   - settings.go  configurações em app_kv (públicas, seguras e KV genérico)
//   - packages.go  pacotes/grupos e a ligação download → pacote
//   - intercept.go histórico do interceptador (proxy)
//   - filecache.go cache de /file-info (tabela file_info_cache)
//   - legacy.go    controle das migrações de configuração do app antigo
//   - history.go   histórico de downloads (tabela download_history + FTS5)
package db
