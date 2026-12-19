package torrentengine

import (
	"database/sql"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/storage"
)

// FileStatus descreve um arquivo interno do torrent e seu progresso; Selected
// reflete a seleção efetiva usada pela interface para marcar os arquivos.
type FileStatus struct {
	Index          int    `json:"index"`
	Path           string `json:"path"`
	Size           int64  `json:"size"`
	BytesCompleted int64  `json:"bytesCompleted"`
	Selected       bool   `json:"selected"`
}

// PeerStatus representa uma conexão de peer ativa: a taxa vem da estatística
// acumulada da biblioteca e PercentPieces é o percentual de peças anunciado
// por aquele peer, usado pelo painel de detalhes do torrent.
type PeerStatus struct {
	Address       string  `json:"address"`
	ClientName    string  `json:"clientName,omitempty"`
	Source        string  `json:"source"`
	DownloadBps   float64 `json:"downloadBps"`
	PieceCount    int     `json:"pieceCount"`
	PercentPieces float64 `json:"percentPieces"`
}

// TorrentStatus é o retrato JSON enviado à interface: reúne identificação,
// origem, progresso, taxas, contagem de peers, estado corrente e, quando os
// metadados já chegaram, a lista de arquivos com a seleção aplicada.
type TorrentStatus struct {
	ID             string       `json:"id"`
	InfoHash       string       `json:"infoHash"`
	Name           string       `json:"name"`
	Source         string       `json:"source"`
	SourceKind     string       `json:"sourceKind"`
	DestDir        string       `json:"destDir"`
	TorRequired    bool         `json:"torRequired"`
	Paused         bool         `json:"paused"`
	Checking       bool         `json:"checking"`
	Status         string       `json:"status"` // fetching_metadata|downloading|seeding|paused|checking|error|done
	BytesCompleted int64        `json:"bytesCompleted"`
	TotalBytes     int64        `json:"totalBytes"`
	Progress       float64      `json:"progress"`
	DownloadBps    uint64       `json:"downloadBps"`
	UploadBps      uint64       `json:"uploadBps"`
	NumPeers       int          `json:"numPeers"`
	NumSeeds       int          `json:"numSeeds"`
	CreatedAt      int64        `json:"createdAt"`
	Error          string       `json:"error,omitempty"`
	Files          []FileStatus `json:"files,omitempty"`
}

// record guarda o estado mutável de um torrent gerenciado: o handle da
// biblioteca, o último erro, a seleção de arquivos e as amostras de taxa lidas
// pelo sampler. O mutex protege também as trocas de paused/checking feitas
// enquanto o status é montado para a interface.
type record struct {
	id          string
	source      string
	sourceKind  string
	destDir     string
	torRequired bool
	paused      bool
	createdAt   int64

	mu         sync.Mutex
	t          *torrent.Torrent
	err        string
	checking   bool
	selection  map[int]bool // nil = todos os arquivos selecionados
	lastRead   int64
	lastWrite  int64
	lastSample time.Time
	downBps    uint64
	upBps      uint64
}

// Engine mantém os clients BitTorrent direto e isolado por Tor, o catálogo de
// torrents em memória e o acesso ao SQLite para persistir e restaurar estado.
// e.mu protege direct/tor/torSocksPort/managed; record.mu é sempre interno a
// cada registro, então um status lento não bloqueia Add/Remove de outro id.
type Engine struct {
	db *sql.DB

	mu           sync.Mutex
	direct       *torrent.Client
	tor          *torrent.Client
	torSocksPort int
	managed      map[string]*record

	// completionDir é a pasta onde fica o banco que guarda quais pedaços de cada
	// torrent já foram baixados e conferidos. Vazio = comportamento da biblioteca
	// (um .torrent.db dentro de cada pasta de destino), usado só nos testes.
	completionDir  string
	completionOnce sync.Once
	completion     storage.PieceCompletion
	completionErr  error

	closeOnce sync.Once
}
