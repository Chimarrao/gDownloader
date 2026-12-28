# Migração Rust → Go

## Arquitetura atual: Go na frente, Rust escondido atrás

A interface fala **só com o Go**. O Go atende o que já migrou e repassa o resto
ao Rust, que roda numa porta interna. Cada rota ou host muda de dono sem a
interface notar; no dia em que o Rust perder o último host, o repasse é apagado.

```
interface / ponte de API / acesso remoto
        │  (rustPort no index.ts aponta para o Go)
        ▼
   Go (porta pública, escreve o api-port)
   ├─ atende: /health /providers /detect /history /packages /links /system
   │          /stats /archive-passwords /torrents /config (leituras) ...
   ├─ /config (escritas), /captcha/submit, /config/downloads, /config/test-proxy
   │          → vão ao Rust (ele guarda o estado em memória)
   ├─ /file-info → Go só nos hosts completos (regex em front/routes.go); senão Rust
   ├─ /ws → conexão única: repassa os eventos do Rust + emite os do motor Go
   ├─ /downloads* → Rust, EXCETO hosts de ENGINE_PROVIDERS, que vão ao motor Go
   └─ tudo mais → repasse ao Rust (front/legacy.go)
        │
        ▼
   Rust (porta interna GDL_LEGACY_PORT; dono da fila viva dos hosts não migrados)
```

Código: `backend/go/internal/index.go` (porta de entrada), `internal/engine` (motor de
download em Go), `internal/tools/ws` (relay do WebSocket), `src/main/engine-providers.ts`
(a lista ÚNICA de hosts do motor, enviada aos dois backends em `GDL_ENGINE_PROVIDERS`).

Como o Electron sobe tudo (`startBackendStack` em `src/main/index.ts`): Rust primeiro,
depois Go com `GDL_LEGACY_PORT`. Se o Rust reiniciar, o Electron avisa a porta nova em
`POST /internal/legacy-port` (token do processo). Se o Go cair, `rustPort` passa a
apontar direto para o Rust até o Go reiniciar sozinho (backoff 1s a 15s).

### Progresso da paridade do motor (fase A)

| Item | Estado | Commit |
| --- | --- | --- |
| A1 modelo com todas as colunas do Rust | feito | `ad9f372` |
| A2 download em partes paralelas (`.partN`, `direct_http_parts`) | feito | `da6e719` |
| A3 limite de banda e de downloads simultâneos | feito | `95b766f` |
| A4 retentativa, `rate_limited`, reconnect | feito | `766ae5e` |
| A5 captcha (`/captcha/submit` para o motor) | feito | `395c6bc` |
| A6 rota Tor por download (só com a porta SOCKS já aberta) | feito | `ad2988a` |
| A7 hash e integridade antes de concluir | feito | `1d4f2d5` |
| A8 agrupamento automático em pacote | feito | `422dab2` |
| A9 duplicados, known-urls e contagens de pause-all somando o motor | feito | `8b29296` |
| Paridade da detecção de links (`/detect`) com o Rust | feito | `7b6e8c5` |
| Ligar "Direct HTTP" em `ENGINE_PROVIDERS` | feito | ver próximo commit |
| Padronizar todo o Go | **em andamento** — o placar real fica no bloco automático logo abaixo da tabela | vários |
| Hosts, um por commit (fase B) | **pendente** | — |

**Placar de legibilidade (gerado por `python3 tools/update_progress.py`):**

<!-- AUTO:PLACAR -->
(gerado por tools/update_progress.py em 2026-12-27, HEAD 4458897; NÃO edite à mão)

PLACAR DA MIGRAÇÃO (meta: tudo em 0 e backend/rust apagado):
  linhas de Rust: 0 (início 26512; já saiu 100%)
  arquivos de site (host) no Rust: 0 (início 22; já saiu 100%)
  rotas HTTP no Rust: 0 (início 61; já saiu 100%)

PLACAR DE LEGIBILIDADE: TOTAL 44 violações (meta: 0)
  R1: 1
  R3: 3
  R4: 10
  R5: 8
  R9: 2
  R10: 20

Pacotes com violações (do pior para o melhor):
    15  internal/providers/sites  (R1=1, R4=4, R5=3, R9=1, R10=6)
    12  internal/providers  (R4=2, R5=1, R10=9)
    11  internal/engine  (R4=3, R5=3, R9=1, R10=4)
     3  internal/providers/sites/transferitfake  (R3=3)
     3  .  (R4=1, R5=1, R10=1)

Pacotes JÁ padronizados, com zero violações (29):
  cmd/contract, cmd/megafake, cmd/readability, internal, internal/archive/passwords, internal/captcha, internal/db, internal/db/history, internal/db/migrations, internal/engine/packages, internal/engine/stats, internal/helpers/hashverify, internal/helpers/health, internal/models, internal/providers/sites/engines/onedriveengine, internal/providers/sites/engines/pcloudengine, internal/providers/sites/megafake, internal/providers/sites/teraboxfake, internal/providers/torrent/torrentapi, internal/providers/torrent/torrentengine, internal/tools/capturestate, internal/tools/clicknload, internal/tools/config, internal/tools/integrity, internal/tools/links, internal/tools/proxyintercept, internal/tools/reconnect, internal/tools/system, internal/tools/ws

PRÓXIMO PASSO: o primeiro item da lista PENDENTE da §0 (fase e item), ou o site da fila da Fase 3.
<!-- /AUTO:PLACAR -->

### Posse de um host (como um host muda de dono)

Um host pertence a UM backend. Quando `ENGINE_PROVIDERS` lista o nome do provider
(coluna `provider`, ex.: `PixelDrain`): o Go cria o motor, `POST /downloads` desse host
vai ao motor, ações por id vão a quem tem o id, `GET /downloads` junta as duas filas,
e o Rust **não restaura nem agenda** esses downloads ao iniciar. Lista vazia (hoje):
o motor nem existe e o Rust baixa tudo.

O motor ainda NÃO tem paridade com o Rust (baixa em um fluxo só, sem partes paralelas,
sem captcha, sem Tor por arquivo, `Item` com menos campos). Por isso a lista está vazia.
Ver "Lacunas do motor" abaixo.

### Lacunas conhecidas da porta de entrada

- `/downloads/duplicates` e `/downloads/known-urls` só olham a fila do Rust.
- `pause-all`, `resume-all`, `DELETE /downloads/finished` vão aos dois, mas a resposta
  devolvida é a do Rust (contagens do motor não aparecem).
- O agrupamento automático em pacotes na hora de adicionar (Rust, `downloads.rs`) não
  roda para downloads do motor.
- `/detect` e `/file-info` do Go conferem só o HOST em vários provedores; o Rust valida o
  FORMATO do link (ex.: Katfile exige código com 8+ caracteres alfanuméricos; Terabox só
  `/sharing/link`; Archive só `/download/<id>`; MoonDL exige código). Ao portar cada host,
  copiar a validação de formato. `tools/e2e/detect_compare.py` mostra as diferenças.
- pCloud: o `/detect` do Rust devolve "Unknown" (descritor ausente), o do Go "Direct HTTP".

### Lacunas do motor (verificadas no código) — o que impede de habilitar um host

O motor (`internal/engine`) hoje é um protótipo que baixa um arquivo HTTP.
Commit ad9f372 gravou no Item as colunas que o Rust grava (filhos, captcha, hash, rota, miniaturas). `request_headers` continua só na memória, como no upsert do Rust. `package_id` segue fora do UPDATE.

- **Download:** commit da6e719 baixa em `.part0..N` quando o servidor aceita Range e junta o arquivo. Sem Range, continua em um fluxo. Falta: limite de velocidade (global e por download),
  proxy/Tor por arquivo (`network_route`, IsolateSOCKSAuth), conferência de hash esperado
  (`expected_hash`) e checagem de integridade depois de baixar.
- **Retentativa e limites:** commit 95b766f aplica o máximo de downloads e o teto de banda. Commit 766ae5e espera `RATE_LIMIT:segundos:mensagem`, marca `rate_limited` e tenta de novo; queda de rede não gasta o orçamento; arquivo removido, premium e disco cheio não voltam. Commit ad2988a usa SOCKS isolado só se `SetTorPort` já recebeu a porta. Não inicia o Tor. `tor_required` sem porta continua esperando. `auto_tor_on_limit` só entra depois de `rate_limited`. Commit 1d4f2d5 confere o arquivo ao terminar: vazio, HTML de erro e hash `#sha256=` (também md5, sha1, crc32). Hash errado fica `corrupted` e não entra na retentativa. Commit 422dab2 agrupa na hora de adicionar: mesma pasta (URL sem fragmento) ou o mesmo volume (`.partN.rar`, `.r00`, `.z01`, `.001`) entram no mesmo pacote. Um item sozinho não ganha grupo. O `package_id` continua fora do UPDATE de progresso e vai no evento de progresso quando existe. Falta o reconnect.
  nem o reconnect (que já está em Go) ligado ao motor.
- **Captcha:** commit 395c6bc grava o token no motor e volta o item para pendente. O `POST /captcha/submit` do working tree manda o token ao motor quando o id é dele, e ao Rust nos outros. Falta o solver:stage.
- **Pastas:** sem `children`/`selected_children` (hosts que listam arquivos).
- **Metadados:** sem `thumbnail_url/data`, `channel_*`, `duration_secs`, `request_headers`.
- **Modelo:** `engine.Item` tem 27 campos; o `Download` do Rust tem 43.
- **Pós-download:** sem ação pós-download, limpeza de temporários, extração de arquivos.
- **Pacotes:** não agrupa automaticamente ao adicionar (o Rust agrupa por pasta raiz).

Um host só entra em `ENGINE_PROVIDERS` quando o motor cobrir o que esse host usa de
verdade hoje no Rust, com teste. Comparar com `routes/downloads.rs` (mapa das funções
nesta mesma doc).

### Testes da porta de entrada

- `go test -race ./internal/index.go/ ./internal/tools/ws/ ./internal/engine/`
- `python3 tools/e2e/front_e2e.py` (Rust+Go reais, banco temporário, download com WebSocket,
  CORS, queda e volta do Rust). `E2E_ENGINE="Direct HTTP"` roda com o motor baixando.
- `python3 tools/e2e/detect_compare.py` compara `/detect` do Go com o golden congelado do Rust
  (`tools/e2e/detect_golden.json`), já que a rota morta `/detect` saiu do Rust na Fase 2e.

---

(O inventário abaixo é o do Grok; vale para o que ainda falta portar.)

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
| `routes/health.rs` | — | `internal/helpers/health` | COMPLETO. Arquivo Rust apagado. A UI já chamava o Go. A versão no JSON é `0.1.0` (o Rust usava a do Cargo; a suíte ignora `version`). |
| `stats.rs` | 61 | `internal/engine/stats` | PARCIAL. `routes/stats.rs` saiu: `/stats/realtime` é só no Go. O anel de velocidade do Rust continua para o WebSocket da fila. |
| `hash_verify.rs` | 166 | `internal/helpers/hashverify` | PARCIAL. HTTP só no Go. O download Rust ainda chama a função. |
| `integrity.rs` | 198 | `internal/tools/integrity` | PARCIAL. Mesmo caso do hash. |
| `proxy_intercept.rs` | 379 | `internal/tools/proxyintercept` | PARCIAL. Rota em uso no Go. O processo Rust ainda sobe o gerenciador. |
| `ws.rs` | 153 | `internal/tools/ws` | STUB. Go aceita a conexão e não manda Progress/StatusChanged. |
| `reconnect.rs` | — | `internal/tools/reconnect` | COMPLETO no comportamento testado (split do comando, pula, falha, volta, desiste). O arquivo Rust foi apagado. O scheduler ainda pede `POST /reconnect` na porta 48653. |
| `routes/archive_passwords.rs` | — | `internal/archive/passwords` | COMPLETO. Rust apagado. A UI usa o Go. |
| `routes/clicknload.rs` | 223 | — | AUSENTE. |
| `routes/links.rs` | — | `internal/tools/links` | COMPLETO na rota. Arquivo Rust apagado. O preload já mandava `/links` ao Go. |
| `routes/system.rs` | — | `internal/tools/system` | COMPLETO na rota. Arquivo Rust apagado. Disco e lista de discos ficam no Go. |
| `routes/config.rs` | 253 | `internal/tools/config` | PARCIAL. Rota em uso. |
| `routes/captcha.rs` | 208 | `internal/captcha` | PARCIAL. A página HTTP está no Go; o solver fica no Electron. |
| `routes/packages.rs` | — | `internal/engine/packages` | COMPLETO na rota. Arquivo Rust apagado. O assign grava o SQLite; a fila relê `package_id` ao listar e no progresso. |
| `routes/history.rs` | — | `internal/db/history` | COMPLETO na rota HTTP. Arquivo Rust apagado. A interface e o acesso remoto falam com o Go. A busca iguala página, host e dia do Rust. O SQL de “já baixado” dentro do download ainda está em `db.rs`. |
| `routes/providers.rs` | 245 | `providers/handler.go` | PARCIAL. `/providers` e `/detect` no Go. File-info completo só em alguns hosts. |
| `providers/mod.rs` | 1178 | `common.go` + `handler.go` | PARCIAL. Despacho. O `default` de file-info ainda é HEAD. |
| `db.rs` | ~1550 | `internal/db` | PARCIAL. Go não tem upsert/load da fila. |
| `migrations.rs` | 612 | `internal/db/migrations` | PARCIAL. Os dois aplicam o mesmo arquivo. Falta o teste de `PRAGMA table_info` lado a lado. |
| `models.rs` | 685 | `internal/models` | PARCIAL. `Download` do Go usa camelCase; o Rust usa snake_case (sem `rename_all` na struct). Bug de contrato se o Go passar a servir `/downloads`. |
| `routes/downloads.rs` | ~5900 | `internal/engine` | PARCIAL. O Go baixa HTTP direto, arquivo e pasta de PixelDrain, Gofile, MediaFire, Google Drive, OneDrive/SharePoint (arquivo público e pasta :f:) e a pasta pública do pCloud, pausa, retoma, cancela, remove, move, pin, prioridade e o kill switch de Tor (sem ligar o Tor). O JSON vai para o hub `/ws` quando a fila roda. Os hosts de `ENGINE_PROVIDERS` já passam pelo motor; o resto da fila segue no Rust. O limite de velocidade é só gravado. |
| `main.rs` + `lib.rs` | ~425 | `main.go` | PARCIAL. Os dois processos sobem. |

### Providers (file-info no switch do Go: YouTube, Gofile, PixelDrain, Google Drive, MediaFire, OneDrive, pCloud)

| Arquivo | Linhas | Estado no Go |
| --- | ---: | --- |
| `direct_http.rs` | 710 | PARCIAL. `direct_http.go` tem Probe/Download, mas o scheduler não chama. |
| `pixeldrain.rs` | — | COMPLETO (2026-12-22). Arquivo `/u` e lista `/l` no motor Go; `selected_children` filtra pela URL pública; `#item` é ignorado. O `.rs` e o teste Rust foram apagados. `ENGINE_PROVIDERS` inclui PixelDrain. Sem prova no site real. |
| `gofile.rs` | — | COMPLETO (2026-12-22). Arquivo único e pasta no motor Go, com cookie da sessão e `selected_children`. O `.rs` foi apagado. `ENGINE_PROVIDERS` inclui Gofile. Sem prova no site real. |
| `mediafire.rs` | — | COMPLETO (2026-12-22). Arquivo `/file/` e pasta `/folder/` no motor Go, com subpasta e href lido na hora de gravar. O `.rs` e o teste Rust foram apagados. `ENGINE_PROVIDERS` inclui MediaFire. Sem prova no site real. |
| `gdrive.rs` | — | COMPLETO (2026-12-22). Arquivo e pasta pública no motor Go, com subpasta e link lido na hora de gravar. Página de cota não é gravada. O `.rs` e os testes Rust foram apagados. `ENGINE_PROVIDERS` inclui Google Drive. Sem prova no site real. |
| `youtube.rs` | — | COMPLETO (2026-12-23). Vídeo, playlist e canal no motor Go pelo yt-dlp: progresso por fases, pausa que mata o ffmpeg, pasta temporária interna para disco externo, sessão exigida vira erro definitivo. Provado ao vivo. O `.rs` e os testes foram apagados. |
| `akirabox.rs` | 181 | PARCIAL. Helper HTTP existe; file-info do switch é HEAD. |
| `1fichier.rs` `rapidgator.rs` `sendnow.rs` `brfiles.rs` `brupload.rs` `drime.rs` `moondl.rs` `transferit.rs` `archive.rs` | vários | PARCIAL. Há parser no Go. O switch de file-info não chama. Download no Rust. |
| `mega.rs` | — | COMPLETO (2026-12-23). Arquivo e pasta cifrados no motor Go (AES-CBC/ECB/CTR), com retomada, partes e 509/x-mega-time-left como espera. Provado ao vivo. O `.rs` ficou só com a criptografia do Transfer.it. |
| `terabox.rs` | — | COMPLETO (2026-12-23). Lista e baixa pelo motor Go; o helper do Electron lista, salva na conta e devolve o endereço com a sessão; o Go baixa direto e apaga a cópia. Provado ao vivo na conta do dono. O `.rs` e os testes foram apagados. |
| `katfile.rs` | 300 | AUSENTE no Go. Passa pelo Electron. |
| `sharepoint.rs` `onedrive_business.rs` | — | COMPLETO (2026-12-23). Arquivo público com `?download=1` e pasta `:f:` no motor Go. Seleção pelo caminho no servidor. Login não foi inventado. Os `.rs` e o teste Rust foram apagados. `ENGINE_PROVIDERS` inclui OneDrive. O sidecar da porta 48653 continua para o pCloud. Sem prova no site real. |
| `pcloud.rs` | — | COMPLETO (2026-12-23). Pasta pública no motor Go. Seleção pelo fileid. O link temporário é pedido na hora de gravar. O `.rs` foi apagado. `ENGINE_PROVIDERS` inclui pCloud. O sidecar da porta 48653 continua de pé. Sem prova no site real. |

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

**Fase 1 concluída (2026-12-18):** `cmd/contract` passa 16/16 e o `front_e2e.py` exige isso no cenário
`contrato`. `/providers` e `/detect` devolvem os campos `null` das capabilities (e `/providers` não
tem `icon` nem pCloud, como o Rust); `ticks` do `/stats/realtime` é volátil no contrato;
`GET /config/public` em banco novo devolve os padrões de `models.DefaultPublicSettings()`;
migrações de esquema vão para `schema_migrations` e as de configuração para `app_kv`
(`legacy_config_migrations`), como o Rust. **Fase 2a concluída:** Click'n'Load agora vive em
`internal/tools/clicknload` (porta 9666, roteando pelo mesmo POST /downloads) e o Rust
perdeu `routes/clicknload.rs`, `create_cnl_router` e o listener. Próximo passo: Fase 2, item b
(/config/test-proxy real). **Fase 2b concluída:** `/config/test-proxy` é servido por
`internal/tools/config` com proxy HTTP/SOCKS5/Tor real (check.torproject.org) e a rota saiu do Rust. **Fase 2c concluída:** `/file-info/cache` (GET/DELETE) e
`/file-info/cache/stats` são atendidos pelo Go (contrato + e2e) e saíram do Rust. **Fase 2d concluída:**
Rust e Go subiam os dois o proxy de interceptação em 127.0.0.1:9667; `proxy_intercept.rs` (379 linhas),
`sua chamada no main.rs`, a rota em `lib.rs` e a dependência `rcgen` foram apagados. O Go é o único
dono do proxy e das rotas /intercept*. **Fase 2e concluída (Fase 2 inteira):** as rotas mortas
`/providers`, `/detect` e GET `/captcha` saíram do Rust; `detect_compare.py` passou a comparar o Go
com o golden congelado `tools/e2e/detect_golden.json`. **Fase 3, PixelDrain, Gofile, MediaFire, Google Drive, OneDrive/SharePoint e pCloud concluídos (2026-12-23):** arquivo e pasta no motor Go; `pixeldrain.rs`, `gofile.rs`, `mediafire.rs`, `gdrive.rs`, `sharepoint.rs`, `onedrive_business.rs` e `pcloud.rs` apagados. Próximo passo: Fase 3 concluída; segue a Fase 4.

Fase 0 desta rodada: inventário corrigido, mapa acima, suíte em `backend/go/cmd/contract` e golden files em `testdata/` gravados do Rust num banco vazio.

`routes/stats.rs` foi apagado. `pixeldrain.rs`, `gofile.rs`, `mediafire.rs`, `gdrive.rs`, `sharepoint.rs`, `onedrive_business.rs` e `pcloud.rs` também: o motor Go baixa esses hosts (arquivo e pasta). Apagar o `.rs` de um host só no commit em que esse host entra em `ENGINE_PROVIDERS`. pCloud entrou em `ENGINE_PROVIDERS`. O sidecar da porta 48653 continua de pé para as rotas `/pcloud/*`.

**Fase 3 concluída (2026-12-23):** Mega, TeraBox, YouTube, Internet Archive, Drime, MoonDL, BRFiles, Transfer.it, Rapidgator, 1Fichier, Send.now, AkiraBox, Katfile e BRUpload também baixam pelo motor Go (um commit por site); os `.rs` de todos foram apagados e `detect_provider` do Rust devolve sempre `None`. Caixa de ferramentas dos sites de página+formulário: `sites/flow.go`; helpers do Electron: `sites/helper.go` e `sites/helperjob.go` (o motor conduz o job). Não provados ao vivo (sem link no histórico): Send.now, AkiraBox, BRFiles, MoonDL, Transfer.it e BRUpload; Drime devolve 403 do próprio site no download. Detalhes e pendências no `prompt.txt`.

**Fase 4 concluída (2026-12-27):** `backend/rust` foi apagado (tags `rust-final` e `rust-last`). A fila Go absorveu o que só o Rust fazia (Tor global, kill switch, stats_tick, duplicados, política de falhas, Add completo com duplicate_action, vigia de travamento, reconexão, troca de circuito Tor). O Electron sobe só o Go.

Próximo passo: provar ao vivo os sites sem link, zerar o placar de legibilidade e o teste de órfãos do `npm run dev`. `POST /config/downloads` e `POST /captcha/submit` (id que não é do motor) continuam no Rust porque acordam a fila em memória.
