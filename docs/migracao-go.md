# Migração do backend Rust para Go

Inventário de `backend/rust/src` (26.512 linhas) contra `backend/go`.
"Em uso" quer dizer que `fetchBackend()` em `src/preload/index.ts` já manda a rota ao Go.
O download em si (`/downloads` e o scheduler) continua no Rust.

Ordem: módulos isolados, um provider por vez, depois `db.rs`/`models.rs`, por último `routes/downloads.rs`.
Cada passo só troca o roteamento e apaga o Rust correspondente no mesmo commit, com teste de paridade.

## Isolados

| Rust | Linhas | Go | Estado |
| --- | ---: | --- | --- |
| `stats.rs` + `routes/stats.rs` | 61 | `internal/stats` | Em uso. Conferir paridade e apagar o Rust. |
| `hash_verify.rs` | 166 | `internal/hashverify` | Em uso (`/hash`). Conferir paridade. |
| `integrity.rs` | 198 | `internal/integrity` | Em uso (`/integrity`). Conferir paridade. |
| `proxy_intercept.rs` | 379 | `internal/proxyintercept` | Em uso (`/intercept`). Conferir paridade. |
| `ws.rs` | 153 | `internal/ws` | Stub. O Go aceita o socket e não emite progresso. O scheduler está no Rust. |
| `reconnect.rs` | 119 | `internal/reconnect` | Movido. O Rust só faz POST em `127.0.0.1:48653/reconnect`. |
| `routes/health.rs` | 43 | `internal/health` | Em uso. |
| `routes/history.rs` | 157 | `internal/history` | Em uso. |
| `routes/config.rs` | 253 | `internal/config` | Em uso. |
| `routes/captcha.rs` | 208 | `internal/captcha` | Em uso. O solver de verdade ainda está no processo Electron. |
| `routes/packages.rs` | 129 | `internal/packages` | Em uso. O assign grava o SQLite; o Rust relê `package_id` na listagem. |
| `routes/links.rs` | 349 | `internal/links` | Em uso. |
| `routes/system.rs` | 271 | `internal/system` | Em uso. |
| `routes/providers.rs` | 245 | `internal/providers/handler.go` | Em uso para `/providers` e `/detect`. |
| `routes/archive_passwords.rs` | 124 | `internal/archivepasswords` | Movido. A UI fala com o Go. |
| `routes/clicknload.rs` | 223 | — | Ausente. |

## Providers

`GetFileInfo` no Go só tem caminho próprio para YouTube, Gofile, PixelDrain e Google Drive.
MediaFire entra no switch e cai num HEAD genérico (`handler.go`, `fetchMediaFireInfo`).
O `default` do switch também é HEAD. Por isso o preload só manda `/file-info` ao Go nesses quatro hosts.
Nenhum provider está completo: o download do arquivo ainda é `routes/downloads.rs`.

| Rust | Linhas | Go | Estado |
| --- | ---: | --- | --- |
| `providers/pixeldrain.rs` | 333 | `providers/pixeldrain.go` | File-info em uso. Download no Rust. |
| `providers/gofile.rs` | 516 | `providers/gofile.go` | File-info em uso. Download no Rust. |
| `providers/gdrive.rs` | 776 | `providers/gdrive.go` | File-info em uso. Download no Rust. |
| `providers/youtube.rs` | 1246 | `providers/youtube.go` | File-info em uso, com fallback ao Rust se a sessão falhar. |
| `providers/mediafire.rs` | 584 | `providers/mediafire.go` | Stub (HEAD). A UI ainda pergunta ao Rust. |
| `providers/direct_http.rs` | 710 | `providers/direct_http.go` | Parcial. O download paralelo continua no Rust. |
| `providers/1fichier.rs` | 814 | `providers/1fichier.go` | Arquivo Go existe; file-info cai no HEAD. |
| `providers/mega.rs` | 895 | — | Ausente. |
| `providers/katfile.rs` | 300 | — | Ausente. O fluxo real passa pelo Electron (`katfile-service.ts`). |
| `providers/rapidgator.rs` | 550 | `providers/rapidgator.go` | Arquivo Go existe; file-info cai no HEAD. |
| `providers/terabox.rs` | 917 | — | Ausente no Go. O fluxo real passa pelo Electron. |
| `providers/sendnow.rs` | 625 | `providers/sendnow.go` | Arquivo Go existe; file-info cai no HEAD. |
| `providers/brfiles.rs` | 637 | `providers/brfiles.go` | Arquivo Go existe; file-info cai no HEAD. |
| `providers/brupload.rs` | 702 | `providers/brupload.go` | Arquivo Go existe; file-info cai no HEAD. |
| `providers/drime.rs` | 431 | `providers/drime.go` | Arquivo Go existe; file-info cai no HEAD. |
| `providers/moondl.rs` | 426 | `providers/moondl.go` | Arquivo Go existe; file-info cai no HEAD. |
| `providers/transferit.rs` | 392 | `providers/transferit.go` | Comentário no Go: stub. |
| `providers/akirabox.rs` | 181 | `providers/akirabox.go` | Arquivo Go existe; file-info cai no HEAD. |
| `providers/archive.rs` | 377 | `providers/archive.go` | Arquivo Go existe; não é host de download. |
| `providers/pcloud.rs` | 277 | `internal/pcloudengine` | Motor de download no Go. File-info ainda no Rust. |
| `providers/onedrive_business.rs` | 299 | `internal/onedriveengine` | Motor de download no Go. File-info ainda no Rust. |
| `providers/sharepoint.rs` | 306 | `providers/sharepoint.go` | Arquivo Go existe; file-info cai no HEAD. |
| `providers/mod.rs` | 1178 | `providers/common.go` + `handler.go` | Despacho. Continua dividido. |
| `providers/tests/*.rs` | ~700 | `youtube_test.go` só | Os testes Rust são a especificação de paridade. |

## Núcleo (por último)

| Rust | Linhas | Go | Estado |
| --- | ---: | --- | --- |
| `models.rs` | 685 | `internal/models/models.go` | Parcial. Vários campos Go ainda estão em camelCase; `package_id` já segue o Rust. |
| `migrations.rs` | 612 | `internal/migrations` | Os dois rodam no mesmo SQLite. Têm que continuar idempotentes e iguais. |
| `db.rs` | 1619 | `internal/db/db.go` | Parcial. A fila ao vivo mora no `HashMap` do Rust, não no Go. |
| `routes/downloads.rs` | 5855 | — | Ausente. Fila, retentativa, partes paralelas, captcha de download. |
| `lib.rs` + `main.rs` | 425 | `main.go` | Os dois processos sobem juntos. |
| `ws.rs` (de novo) | 153 | stub | Sai junto com `downloads.rs`, porque o progresso nasce lá. |

## Próximo commit

Portar o file-info do MediaFire (hoje é um HEAD genérico) com os testes do Rust, e só então incluir o host em `GO_FILE_INFO_HOSTS`. O arquivo Rust continua até o scheduler de download sair de `routes/downloads.rs`.
