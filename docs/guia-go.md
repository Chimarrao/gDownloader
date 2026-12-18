# Go para quem vem de PHP — guia curto do backend

Este guia explica, com comparações com PHP, os conceitos de Go usados no
`backend/go`, mostra o mapa dos pacotes e segue o caminho de uma requisição
`POST /downloads` do roteador até o banco.

## 1) As 10 ideias de Go que aparecem no projeto

1. **struct** — parecido com uma classe só com propriedades (sem métodos
   declarados dentro do corpo). Ex.: `engine.Item` tem os campos do download e
   as tags `json:"..."` dizem o nome no JSON.
   ```go
   type Item struct {
       ID     string `json:"id"`
       Status string `json:"status"`
   }
   ```
2. **método** — uma função com receptor, como `func (s *Service) Add(...)`.
   O receptor `s *Service` é o `$this` do PHP; o `*` indica que o método pode
   alterar o objeto original (ponteiro).
3. **interface** — um contrato: só lista os métodos que um tipo precisa ter.
   Ex.: `front.Engine` diz que o motor precisa saber `OwnsURL`, `Has`, `List`
   e `Handler`. Em PHP é parecido com uma `interface`, mas a implementação é
   implícita: basta ter os métodos.
4. **erro como valor** — funções devolvem `(valor, error)` em vez de lançar
   exceção (não há `try/catch`). Quem chama testa `if err != nil`. Use
   `fmt.Errorf("ação %s: %w", id, err)` para acrescentar contexto e manter o
   erro original com `errors.Is/As`. Valores sentinela como `ErrNaoEncontrado`
   permitem comparar sem olhar texto.
5. **defer** — adia uma chamada para quando a função terminar, como um
   `finally` curto. Usado para `resp.Body.Close()` e `file.Close()`.
6. **goroutine** — uma função que roda em paralelo (`go s.run(id)`), parecida
   com `pcntl_fork`/processo em segundo plano, mas leve e dentro do mesmo
   processo. Toda goroutine precisa de dono e fim (contexto/cancelamento).
7. **canal** — fila segura entre goroutines (`chan Event`). Quem publica manda;
   quem escuta recebe (`for ev := range ch`). A seta na direção limita quem
   envia (`<-chan`) ou só recebe (`chan<-`).
8. **context** — carrega cancelamento e prazo por toda uma operação de rede ou
   banco. `context.WithCancel` cria um cancelar; chamar `cancel()` interrompe
   leituras HTTP e esperas. Sempre primeiro parâmetro em operação de rede.
9. **ponteiro** — endereço de uma variável (`&x`, `*x`). Serve para compartilhar
   a mesma struct mutável sem copiar, e para representar "pode ser nulo"
   (`*string`). Em Go não há `null`: o equivalente é `nil`.
10. **pacote** — uma pasta com arquivos `package nome`. Tudo com inicial
    MAIÚSCULA é exportado (público, como `public` em PHP); minúscula é privado
    ao pacote. Imports são explícitos (`gdownloader-go/internal/engine`).

## 2) Mapa do backend (`backend/go`)

Há uma explicação simples de cada pasta, em linguagem de iniciante, no `pastas.md` (na raiz).
A tabela abaixo diz onde começar a ler cada uma.

| Pasta | Papel | Por onde começar |
| --- | --- | --- |
| `main.go` | Sobe o processo Go: abre o SQLite, migra, cria a porta de entrada, o motor e as rotas. | `main()` |
| `internal/index.go` | Porta de entrada pública (pacote `front`). Atende o que é do Go e repassa o resto ao Rust. O arquivo tem seções: repasse ao Rust, roteamento, `/downloads` por dono, known-urls, captcha, ligar o motor. | `New`, `Legacy` |
| `internal/engine` | Fila e motor de download em Go: Add, Pause/Resume, agendador, partes paralelas, retry, captcha, Tor, hash, restore. | `service.go`, `finish.go`, `handler.go` |
| `internal/engine/packages` | Os grupos (pacotes) de downloads: listar, criar, apagar, colocar/tirar um download. | `handler.go` |
| `internal/engine/stats` | Velocidade por segundo, em memória, para o gráfico `/stats/realtime`. | `stats.go` |
| `internal/db` | Todo o acesso ao SQLite compartilhado (config, histórico, cache, fila). | `doc.go`, `open.go` |
| `internal/db/history` | Rotas do histórico de downloads (o SQL fica em `internal/db/history.go`). | `handler.go` |
| `internal/db/migrations` | Cria e atualiza as tabelas (idempotente, compartilhado com o Rust). | `migrations.go` |
| `internal/models` | Structs JSON da API (`download.go`, `settings.go`, `records.go`). | `Download`, `PublicSettings`, `FileInfo` |
| `internal/captcha` | Página de captcha e encaminhamento do token. | `handler.go` |
| `internal/archive/passwords` | Senhas de arquivos compactados que o extrator já testou. | `repository.go` |
| `internal/helpers/hashverify` | Confere hash (md5, sha1, sha256, crc32) de um arquivo. | `hashverify.go` |
| `internal/helpers/health` | `GET /health`. | `handler.go` |
| `internal/tools/capturestate` | Guarda o texto do Capturador de Links (rascunho automático). | `handler.go` |
| `internal/tools/config` | Rotas `/config/*` (leituras e escritas, porta do Tor). | `handler.go` |
| `internal/tools/integrity` | Checagem rápida do arquivo baixado (vazio, tamanho, HTML disfarçado). | `integrity.go` |
| `internal/tools/links` | Importa `.dlc`, `.ccf` e `.rsdf`. | `handler.go` |
| `internal/tools/reconnect` | Pede IP novo quando um site bloqueia por cota. | `service.go` |
| `internal/tools/system` | Uso e lista de discos. | `disks.go` |
| `internal/tools/ws` | WebSocket `/ws`: eventos do motor Go e relay dos eventos do Rust. | `handler.go` |
| `internal/tools/proxyintercept` | Proxy local que captura downloads do navegador e as rotas `/intercept/*`. | `handler.go` |
| `internal/providers` | Camada HTTP dos sites: `/providers`, `/detect`, `/file-info` e o cache dessas respostas. | `handler.go` |
| `internal/providers/sites` | Um arquivo por site: reconhecer o link (host e formato), file-info e resolver o link real. `detection.go` decide a qual site o link pertence. | `detection.go`, `common.go` |
| `internal/providers/sites/engines/onedriveengine` | Motor OneDrive/SharePoint em Go (cookie anônimo, API OData, download com Range). | `client.go`, `job.go` |
| `internal/providers/sites/engines/pcloudengine` | Motor pCloud em Go (publinkData, API de download e Range). | `client.go`, `job.go` |
| `internal/providers/torrent/torrentengine` | Motor BitTorrent em Go, com client isolado por Tor (kill switch). | `engine.go` |
| `internal/providers/torrent/torrentapi` | Rotas `/torrents/*` sobre o motor BitTorrent. | `handler.go` |
| `cmd/readability` | Placar de legibilidade do código Go. | `main.go` |
| `cmd/contract` | Confere o backend vivo contra as respostas gravadas do Rust (`go run ./cmd/contract -base URL`). | `main.go`, `compare.go` |

## 3) Caminho de `POST /downloads` até o banco

1. `main.go` monta o roteador `mux` e chama
   `gateway.EnableEngine(...)` (`internal/index.go`). Se
   `GDL_ENGINE_PROVIDERS` tem nomes, o motor nasce (`engine.New`) e
   `front.RegisterDownloads` registra `/downloads`.
2. A requisição chega em `front.addDownload` (`internal/index.go`).
   Ele lê o JSON e chama `motor.OwnsURL(url)`
   (`internal/engine/ownership.go`).
3. `OwnsURL` chama `sites.DetectProviderName(url)`, que usa as regras de
   `internal/providers/sites/detection.go` e dos `Matches()` de cada provider. Se o
   nome está em `owned`, vai ao motor; senão, repassa ao Rust (`legacy.go`).
4. No motor, `engine.Register` (`internal/engine/handler.go`) chama
   `handleCollection` → `Service.Add` (`internal/engine/service.go`).
5. `Add` chama `s.plan(ctx, url)` (`internal/engine/resolve.go`), que decide o
   provider, o nome, o tamanho, o link real e o header (ex.: cookie do Gofile).
6. `Add` monta o `engine.Item`, grava no SQLite com `Save`
   (`internal/engine/store.go`, tabela `downloads`) e coloca no mapa em
   memória. Depois publica evento (`events.go`), registra evento
   (`record.go`/`download_events`) e chama `s.schedule()`
   (`internal/engine/scheduler.go`).
7. O agendador escolhe pendentes respeitando limite de downloads e chamada
   `s.run(id)` em goroutine. `run` chama `transfer` (`parts.go`), que baixa
   em `.partN` quando há Range ou em fluxo único (`fetch.go`), verifica hash
   (`verify.go`) e salva o estado final no banco.
8. Eventos de progresso/status saem em `Service.Events()` e no hub `/ws`
   (`internal/tools/ws`), no formato snake_case que a interface espera.

## Estado da padronização

O placar muda a cada commit e é reescrito sozinho em `docs/migracao-go.md` (bloco "Placar de
legibilidade") por `python3 tools/update_progress.py`. Para ver na hora:
`cd backend/go && go run ./cmd/readability -detail 0`.
