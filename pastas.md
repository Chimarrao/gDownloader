# Pastas do backend Go (`backend/go`)

Cada pasta é um "pacote" do Go: um assunto, com seus próprios arquivos. Quatro palavras aparecem
bastante:

- **Interface** — a tela do app, o que você vê e clica.
- **Fila** — a lista de downloads que o app já aceitou baixar.
- **Motor** — a parte que realmente baixa os arquivos.
- **Rust** — o backend antigo, já apagado. O código dele está nas tags `rust-final` e `rust-last`.

```
backend/go/
  main.go                  liga tudo e sobe o servidor
  cmd/
    readability/           placar de legibilidade do código
    contract/              confere o Go contra as respostas gravadas do antigo backend Rust
  internal/
    index.go               a "recepcionista": porta de entrada (pacote front)
    archive/passwords      senhas de arquivos compactados
    captcha                página do captcha
    db/                    banco de dados (+ history, migrations)
    engine/                o motor de download (+ packages, stats)
    models                 as "classes de dados"
    helpers/               hashverify, health
    tools/                 capturestate, config, integrity, links, reconnect,
                           system, ws, proxyintercept
    providers/             rotas HTTP dos sites
      sites/               um arquivo por site de download
        engines/           onedriveengine, pcloudengine
      torrent/             torrentapi, torrentengine
```

## Raiz

- **`main.go`** — O ponto de partida. Abre o banco, prepara as tabelas, liga as rotas e sobe o servidor.

## `cmd/`

- **`cmd/readability`** — Mede o quanto o código Go é fácil de ler (comentários faltando, funções e
  arquivos longos). Não faz parte do app: é o "placar" da limpeza do código.
- **`cmd/contract`** — Confere se o Go responde igual ao antigo Rust. Rodando `go run ./cmd/contract
  -base ENDEREÇO`, ele repete as perguntas gravadas do Rust e avisa onde a resposta do Go é diferente.

## `internal/`

- **`index.go`** — A recepcionista do backend (pacote `front`). Liga a fila de downloads na partida
  (restaura o que estava no banco, aplica o botão Tor e os limites) e entrega ao `main.go` os pontos
  que ele usa: rotas `/downloads`, captcha, Click'n'Load e as configurações que mudam a fila.
- **`archive/passwords`** — Guarda a lista de senhas que o extrator de arquivos já testou, para
  reaproveitar nas próximas extrações.
- **`captcha`** — Mostra a página do captcha e recebe o resultado em `POST /captcha/submit`. Quem
  resolve o desafio é o navegador do Electron; o Go só monta a página e grava o token.
- **`db`** — Todo o acesso ao banco SQLite fica aqui, então o resto do código não escreve SQL.
  Em PHP seria a camada de *model*/DAO.
  - **`db/history`** — As rotas do histórico de downloads: listar com busca, gravar, apagar um item
    ou limpar tudo. É o *controller*; o SQL fica em `db`.
  - **`db/migrations`** — Cria e atualiza as tabelas do banco a cada partida. É seguro rodar várias
    vezes, e aceita bancos criados pelo antigo Rust.
- **`engine`** — O motor de download: fila, partes paralelas, pausa, retomada, limite de velocidade,
  tentativas, captcha, Tor, vigia de travamento, reconexão do roteador e todos os sites.
  - **`engine/packages`** — Os "grupos" de downloads: listar, criar, apagar, colocar um download num
    grupo e tirar de lá.
  - **`engine/stats`** — Guarda um ponto de velocidade por segundo, em memória, para o gráfico em
    tempo real da interface.
- **`models`** — As "classes de dados" que viajam em JSON entre a interface e os backends (download,
  configurações, pacote, evento). Os nomes dos campos são um contrato: não renomeie sem conferir.

### `helpers/`

- **`helpers/hashverify`** — Confere o hash (md5, sha1, sha256, crc32) de um arquivo baixado contra
  o valor esperado, como o `#sha256=...` que o link anuncia.
- **`helpers/health`** — Uma rota só (`GET /health`) para saber se o backend está de pé.

### `tools/`

- **`tools/capturestate`** — Funciona como o rascunho de e-mail que se salva sozinho. O Capturador de
  Links é a tela onde você cola vários links antes de mandá-los para baixar; este pacote guarda esse
  texto no banco, então se o app fechar antes de você adicionar os links, eles voltam quando abrir.
- **`tools/config`** — Atende as rotas `/config/*`: lê e grava as configurações e credenciais do
  usuário e avisa o motor de torrents qual é a porta do Tor.
- **`tools/integrity`** — Checagem rápida depois do download: arquivo não vazio, tamanho certo e não
  é uma página HTML de erro disfarçada de arquivo.
- **`tools/links`** — Importa listas de links de arquivos de gerenciadores de download (`.dlc`,
  `.ccf`, `.rsdf`) e devolve as URLs que estavam dentro.
- **`tools/reconnect`** — Pede um IP novo (rodando o comando que o usuário configurou, como o script
  do roteador) quando um site bloqueia por limite de downloads. Nunca liga o Tor sozinho.
- **`tools/system`** — Informa o uso e a lista de discos da máquina (`/system/disk` e
  `/system/disks`).
- **`tools/ws`** — O WebSocket (`/ws`) que entrega o progresso dos downloads à interface, juntando os
  eventos da fila (progresso, status, stats_tick...).
- **`tools/proxyintercept`** — Proxy local que "enxerga" downloads feitos no navegador e manda os
  links para o app, mais as rotas `/intercept/*` para a interface ver o que foi capturado.

### `providers/`

- **`providers`** (a pasta em si) — As rotas HTTP dos sites: `/providers` (lista dos sites),
  `/detect` (de qual site é um link) e `/file-info` (nome e tamanho do arquivo).
- **`providers/sites`** — Um arquivo por site de download (Mega, MediaFire, Gofile...): reconhece o
  link, descobre nome e tamanho e resolve o endereço real do arquivo. O `detection.go` decide a qual
  site um link pertence.
  - **`sites/engines/onedriveengine`** — Motor que baixa links públicos de OneDrive for Business e
    SharePoint, com retomada. Roda numa porta interna fixa.
  - **`sites/engines/pcloudengine`** — Motor que baixa links públicos do pCloud (pastas inteiras),
    com retomada. Também roda numa porta interna fixa.
- **`providers/torrent`** — Tudo de torrent, em dois pacotes:
  - **`torrent/torrentengine`** — O cliente BitTorrent em Go puro, sem programa externo. Pode forçar
    um torrent a passar só pelo Tor (se o usuário ligou).
  - **`torrent/torrentapi`** — As rotas HTTP de torrent (`/torrents`): adicionar, listar, pausar,
    retomar, remover. Só traduz o HTTP para chamadas ao `torrentengine`.
