# Migração Rust → Go

Atualizado depois de ler o código (não só o inventário anterior).
Legenda: **COMPLETO** = paridade coberta por teste e a rota já é do Go.
**PARCIAL** = Go faz uma parte e o Rust ainda faz o resto.
**STUB** = arquivo Go existe mas não cumpre o contrato.
**AUSENTE** = não há equivalente no Go. Confirmado por busca no código.

Tag local `rust-final` aponta para `c684c36` (antes de apagar o Rust). Não foi enviada ao remoto.

## Contratos verificados

- Pronto: o Rust imprime `READY:{"port","dbPath"}` e `PORT:n` (`main.rs`). O Go imprime `READY:{"port"}` e `PORT:n` (`main.go`). `parseRustReadyPort` aceita os dois.
- `backend/database/api-port` é escrito só pelo Rust, ao lado do banco. O Go não grava esse arquivo.
- `api-bridge.json` é da ponte Electron (`src/main/api-bridge.ts`), não do backend. Porta padrão 9788, à parte do backend.
- `GDL_API_HOST/PORT/TOKEN` no Rust mudam o bind do próprio backend. No Electron, os mesmos nomes configuram a ponte, com outro padrão. São dois usos.
- Click'n'Load (`/flash/*`, `/jdcheck.js`) existe só no Rust, na porta 9666. No Go: **AUSENTE** (busca em `backend/go` não achou).
- `/hash` e `/integrity` não estão no router do Rust. São rotas do Go. O Rust usa `hash_verify` e `integrity` por dentro do download.
- WebSocket do Go não emite progresso. O preload conecta no Rust primeiro.
- `rustPort` / `getBackendPort` / `getRustPort` ainda apontam para o processo Rust em `src/main/index.ts`, `api-bridge.ts`, `remote-access-server.ts` e no WebSocket do preload.

## Rotas do Rust (lib.rs + proxy_intercept.rs)

`/health` `/ws` `/providers` `/detect` `/file-info` `/file-info/cache` (GET e DELETE) `/file-info/cache/stats`
`/config/public` (GET, POST) `/config/test-proxy` `/config/legacy-migrations` (GET, POST) `/config/downloads` `/config/tor-runtime` `/config/secure` (GET, POST)
`/history` (GET, POST, DELETE) `/history/hosts` `/history/item` `/history/:id`
`/links/import-container`
`/downloads` (GET, POST) `/downloads/duplicates` `/downloads/known-urls` `/downloads/:id/events` `/downloads/finished` `/downloads/pause-all` `/downloads/resume-all`
`/downloads/:id/pause|resume|retry|restart|force|priority|speed-limit|parallel-parts|move|pin|auto-tor|tor-required`
`/downloads/:id` DELETE `/downloads/:id/remove` `/downloads/:id/remove-with-files`
`/captcha` `/captcha/submit` `/stats/realtime` `/system/disk` `/system/disks`
`/packages` (GET, POST) `/packages/:id` `/packages/:package_id/assign/:download_id` `/packages/unassign/:download_id`
`/intercept` `/intercept/status` `/intercept/history`
Click'n'Load, outro listener: `/flash/add` `/flash/addcrypted` `/flash/addcrypted2` `/jdcheck.js`

## Arquivos Rust

| Arquivo | Linhas | Go | Estado |
| --- | ---: | --- | --- |
| `routes/health.rs` | — | `internal/health` | COMPLETO. Arquivo Rust apagado. A UI já chamava o Go. A versão no JSON é `0.1.0` (o Rust usava a do Cargo; a suíte ignora `version`). |
| `stats.rs` | 61 | `internal/stats` | PARCIAL. `routes/stats.rs` saiu: `/stats/realtime` é só no Go. O anel de velocidade do Rust continua para o WebSocket da fila. |
| `hash_verify.rs` | 166 | `internal/hashverify` | PARCIAL. HTTP só no Go. O download Rust ainda chama a função. |
| `integrity.rs` | 198 | `internal/integrity` | PARCIAL. Mesmo caso do hash. |
| `proxy_intercept.rs` | 379 | `internal/proxyintercept` | PARCIAL. Rota em uso no Go. O processo Rust ainda sobe o gerenciador. |
| `ws.rs` | 153 | `internal/ws` | STUB. Go aceita a conexão e não manda Progress/StatusChanged. |
| `reconnect.rs` | — | `internal/reconnect` | COMPLETO no comportamento testado (split do comando, pula, falha, volta, desiste). O arquivo Rust foi apagado. O scheduler ainda pede `POST /reconnect` na porta 48653. |
| `routes/archive_passwords.rs` | — | `internal/archivepasswords` | COMPLETO. Rust apagado. A UI usa o Go. |
| `routes/clicknload.rs` | 223 | — | AUSENTE. |
| `routes/links.rs` | — | `internal/links` | COMPLETO na rota. Arquivo Rust apagado. O preload já mandava `/links` ao Go. |
| `routes/system.rs` | — | `internal/system` | COMPLETO na rota. Arquivo Rust apagado. Disco e lista de discos ficam no Go. |
| `routes/config.rs` | 253 | `internal/config` | PARCIAL. Rota em uso. |
| `routes/captcha.rs` | 208 | `internal/captcha` | PARCIAL. A página HTTP está no Go; o solver fica no Electron. |
| `routes/packages.rs` | — | `internal/packages` | COMPLETO na rota. Arquivo Rust apagado. O assign grava o SQLite; a fila relê `package_id` ao listar e no progresso. |
| `routes/history.rs` | — | `internal/history` | COMPLETO na rota HTTP. Arquivo Rust apagado. A interface e o acesso remoto falam com o Go. A busca iguala página, host e dia do Rust. O SQL de “já baixado” dentro do download ainda está em `db.rs`. |
| `routes/providers.rs` | 245 | `providers/handler.go` | PARCIAL. `/providers` e `/detect` no Go. File-info completo só em alguns hosts. |
| `providers/mod.rs` | 1178 | `common.go` + `handler.go` | PARCIAL. Despacho. O `default` de file-info ainda é HEAD. |
| `db.rs` | ~1550 | `internal/db` | PARCIAL. Go não tem upsert/load da fila. |
| `migrations.rs` | 612 | `internal/migrations` | PARCIAL. Os dois aplicam o mesmo arquivo. Falta o teste de `PRAGMA table_info` lado a lado. |
| `models.rs` | 685 | `internal/models` | PARCIAL. `Download` do Go usa camelCase; o Rust usa snake_case (sem `rename_all` na struct). Bug de contrato se o Go passar a servir `/downloads`. |
| `routes/downloads.rs` | ~5900 | `internal/engine` | PARCIAL. O Go baixa HTTP direto e arquivo único de Pixeldrain, Gofile, MediaFire, Google Drive e link público do OneDrive, pausa, retoma, cancela, remove, move, pin, prioridade e o kill switch de Tor (sem ligar o Tor). O JSON vai para o hub `/ws` quando a fila roda. Ainda não está ligado no `main.go`, então a UI segue no Rust. O limite de velocidade é só gravado. |
| `main.rs` + `lib.rs` | ~425 | `main.go` | PARCIAL. Os dois processos sobem. |

### Providers (file-info no switch do Go: YouTube, Gofile, PixelDrain, Google Drive, MediaFire)

| Arquivo | Linhas | Estado no Go |
| --- | ---: | --- |
| `direct_http.rs` | 710 | PARCIAL. `direct_http.go` tem Probe/Download, mas o scheduler não chama. |
| `pixeldrain.rs` | 333 | PARCIAL. Arquivo `/u/id` baixa no motor Go, com teste local. Lista continua no Rust. A fila não está no `main.go`. |
| `gofile.rs` | 516 | PARCIAL. Arquivo único baixa no motor Go (sessão de convidado e cookie), com teste local. Pasta continua no Rust. A fila não está no `main.go`. |
| `mediafire.rs` | 584 | PARCIAL. Arquivo `/file/` baixa no motor Go, com HTML local. Pasta continua no Rust, e o arquivo Rust continua porque a fila viva ainda chama ele. |
| `gdrive.rs` | 776 | PARCIAL. Arquivo único passa pela confirmação no motor Go, com HTML local. Pasta continua no Rust. O `.rs` continua porque a fila viva ainda chama ele. |
| `youtube.rs` | 1246 | PARCIAL. File-info no Go; sessão inválida volta ao Rust. |
| `akirabox.rs` | 181 | PARCIAL. Helper HTTP existe; file-info do switch é HEAD. |
| `1fichier.rs` `rapidgator.rs` `sendnow.rs` `brfiles.rs` `brupload.rs` `drime.rs` `moondl.rs` `transferit.rs` `archive.rs` `sharepoint.rs` | vários | PARCIAL. Há parser no Go. O switch de file-info não chama. Download no Rust. |
| `mega.rs` `katfile.rs` `terabox.rs` | 895 / 300 / 917 | AUSENTE no Go. Katfile e Terabox passam pelo Electron. |
| `sharepoint.rs` | | PARCIAL. Link público do OneDrive baixa no motor Go com `?download=1`, teste local. Login continua sem suporte. O `.rs` segue na fila viva. |
| `pcloud.rs` `onedrive_business.rs` | 277 / 299 | PARCIAL. Motores de download no Go (`pcloudengine`, `onedriveengine`) chamados pelo Rust na porta 48653. |

## Mapa de `routes/downloads.rs`

Pacotes Go propostos. Nenhuma dessas funções foi portada ainda.

Fila e persistência (`queue`, `repository`):
`add_download`, `add_download_internal`, `list_downloads`, `read_package_ids`, `read_one_package_id`, `refresh_package_id`, `persist_download_snapshot`, `recover_downloads_from_db`, `record_download_event`, `list_download_events`, `check_known_urls`, `normalize_capture_url`, `list_duplicate_downloads`, `cached_file_info_to_file_info`.

Identidade e nome (`identity`):
`normalize_identity_url`, `download_identity_key`, `source_group_key`, `archive_part_base_name`, `group_keys_for`, `apply_custom_filename`, `expected_hash_from_url_fragment`, `expand_home`, `suffix_filename`, `replace_filename_extension`, `fragment_value`, `selected_fragment_value`, `normalize_youtube_merge_format`, `selected_youtube_child_matches`, `unique_destination`, `unique_destination_avoiding_in_flight`, `duplicate_sha256`, `duplicate_http_error`.

Agrupamento (`grouping`):
`auto_group_existing_ungrouped_downloads`, `auto_group_by_source`.

Scheduler (`scheduler`):
`schedule_pending_downloads`, `select_downloads_to_start`, `reschedule_pending_downloads`, `enforce_active_limit`, `rebalance_speed_limits`, `schedule_retry_wakeup`, `schedule_next_retry_wakeup`, `retry_wait_is_current`, `active_file_units`, `provider_parallel_limit`, `run_download`, `run_download_inner`.

Ações da fila (`commands`):
`pause_one`, `pause_download`, `pause_all_downloads`, `resume_download`, `resume_all_downloads`, `retry_download`, `restart_download`, `restart_download_internal`, `force_download`, `cancel_download`, `remove_download`, `remove_download_with_files`, `clear_finished_downloads`, `update_download_priority`, `update_download_speed_limit`, `update_download_parallel_parts`, `move_download`, `move_download_files`, `move_fs_file`, `toggle_pin_download`, `set_auto_tor`, `set_tor_required`.

Rede e Tor (`networkroute`) — não liga o Tor sozinho:
`should_assign_isolated_route`, `tor_required_ready`, `enforce_tor_kill_switch`, `tor_limit_retry_exhausted`, `ensure_download_network_route`, `rotate_download_tor_route`, `refresh_download_tor_exit`, `find_shareable_tor_route`, `new_tor_route`, `cancel_provider_sidecar_download`, `attempt_reconnect_via_go`.

Erros e retry (`retry`):
`prettify_download_error`, `parse_prefixed_error`, `classify_error_kind`, `classify_retry_policy`, `is_permanent_error`, `is_rate_limit_error`, `has_server_reported_wait`, `is_connection_error`, `is_youtube_auth_required_error`, `parse_premium_required_error`, `parse_captcha_error`, `parse_sendnow_manual_verification`, `update_error`, `restore_legacy_fichier_temporary_link_failure`, `restore_folder_child_path_false_positive`, `restore_katfile_rounded_size_false_positive`, `restore_sendnow_challenge_false_complete`, `restore_legacy_mega_retry_overflow`.

Depois do download (`postprocess`):
`verify_completed_download`, `check_completed_download_integrity`, `execute_post_download_action`, `hash_algorithm_label`, `spawn_thumbnail_cache`, `cleanup_temp_artifacts`, `delete_download_artifacts_for_download`, `child_artifact_path`, `remove_empty_parents_until`, `is_dir_empty`, `current_unix_secs`.

## Onde retomar

Fase 0 desta rodada: inventário corrigido, mapa acima, suíte em `backend/go/internal/contract` e golden files em `testdata/` gravados do Rust num banco vazio.

`routes/stats.rs` foi apagado. Os `.rs` de provider continuam: a fila que a interface usa ainda é a do Rust, então apagar `pixeldrain.rs` ou `gofile.rs` agora quebraria o download ao vivo. O próximo arquivo Rust que dá para apagar é o de um host cujo download deixar de passar por `routes/downloads.rs`.

Ainda não dá para fechar. A interface baixa pela fila do Rust. Apagar `backend/rust` agora tira Mega, YouTube, Katfile, captcha, Click'n'Load e o WebSocket que a tela escuta.

Próximo passo: host que ainda exige página, captcha ou helper (1Fichier, Rapidgator, Katfile, Terabox, YouTube, Mega). Lista do Pixeldrain, pastas e o login do OneDrive continuam no Rust. Não registrar `/downloads` no `main.go`. `POST /config/public`, `/config/downloads`, `/config/tor-runtime` e `POST /captcha/submit` continuam no Rust porque acordam a fila em memória. O limite de KiB/s da fila Go ainda não corta a transferência.
