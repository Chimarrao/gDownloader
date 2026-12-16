// Package engine é a fila de downloads em Go.
// O JSON usa snake_case porque a interface lê o formato do Rust
// (id, bytes_downloaded, dest_path). CamelCase aqui quebraria a lista.
package engine

// Item é um download na fila. Os nomes batem com o struct Download do Rust.
type Item struct {
	ID              string  `json:"id"`
	URL             string  `json:"url"`
	Provider        string  `json:"provider"`
	IdentityKey     string  `json:"identity_key"`
	Filename        string  `json:"filename"`
	DestPath        string  `json:"dest_path"`
	Size            uint64  `json:"size"`
	Status          string  `json:"status"`
	BytesDownloaded uint64  `json:"bytes_downloaded"`
	SpeedBps        uint64  `json:"speed_bps"`
	EtaSecs         uint64  `json:"eta_secs"`
	IsFolder        bool    `json:"is_folder"`
	RetryCount      uint32  `json:"retry_count"`
	MaxRetries      uint32  `json:"max_retries"`
	SpeedLimitKib   uint64  `json:"speed_limit_kib"`
	ParallelParts   uint32  `json:"parallel_parts"`
	Priority        int32   `json:"priority"`
	CreatedAt       uint64  `json:"created_at"`
	StartedAt       *uint64 `json:"started_at"`
	CompletedAt     *uint64 `json:"completed_at"`
	LastProgressAt  *uint64 `json:"last_progress_at"`
	Pinned          bool    `json:"pinned"`
	PackageID       *string `json:"package_id"`
	Error           *string `json:"error"`
	ErrorKind       *string `json:"error_kind"`
	AutoTorOnLimit  bool    `json:"auto_tor_on_limit"`
	TorRequired     bool    `json:"tor_required"`
}

// AddRequest é o corpo de POST /downloads.
type AddRequest struct {
	URL           string  `json:"url"`
	DestDir       string  `json:"dest_dir"`
	Filename      *string `json:"filename"`
	MaxRetries    *uint32 `json:"max_retries"`
	ParallelParts *uint32 `json:"parallel_parts"`
	TorRequired   *bool   `json:"tor_required"`
}

// Event é uma mensagem do WebSocket. O campo type distingue o evento,
// no mesmo formato do enum WsEvent do Rust.
type Event struct {
	Type      string  `json:"type"`
	ID        string  `json:"id,omitempty"`
	Bytes     uint64  `json:"bytes,omitempty"`
	Total     uint64  `json:"total,omitempty"`
	Speed     uint64  `json:"speed,omitempty"`
	Eta       uint64  `json:"eta,omitempty"`
	Status    string  `json:"status,omitempty"`
	PackageID *string `json:"package_id,omitempty"`
	Path      string  `json:"path,omitempty"`
	Message   string  `json:"message,omitempty"`
	Error     *string `json:"error,omitempty"`
}
