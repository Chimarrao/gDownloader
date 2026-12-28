// Package engine é a fila de downloads em Go.
// O JSON usa snake_case porque a interface lê o formato do Rust
// (id, bytes_downloaded, dest_path). CamelCase aqui quebraria a lista.
package engine

// Item é um download na fila. Os nomes batem com o struct Download do Rust.
type Item struct {
	ID               string            `json:"id"`
	URL              string            `json:"url"`
	Provider         string            `json:"provider"`
	IdentityKey      string            `json:"identity_key"`
	Filename         string            `json:"filename"`
	DestPath         string            `json:"dest_path"`
	Size             uint64            `json:"size"`
	Status           string            `json:"status"`
	BytesDownloaded  uint64            `json:"bytes_downloaded"`
	SpeedBps         uint64            `json:"speed_bps"`
	EtaSecs          uint64            `json:"eta_secs"`
	DurationSecs     *uint64           `json:"duration_secs"`
	IsFolder         bool              `json:"is_folder"`
	Children         []FileChild       `json:"children"`
	RetryCount       uint32            `json:"retry_count"`
	MaxRetries       uint32            `json:"max_retries"`
	SpeedLimitKib    uint64            `json:"speed_limit_kib"`
	ParallelParts    uint32            `json:"parallel_parts"`
	SelectedChildren []string          `json:"selected_children"`
	ExpectedHash     *ExpectedHash     `json:"expected_hash"`
	RetryAt          *uint64           `json:"retry_at"`
	CaptchaType      *string           `json:"captcha_type"`
	CaptchaSiteKey   *string           `json:"captcha_sitekey"`
	CaptchaPageURL   *string           `json:"captcha_page_url"`
	CaptchaToken     *string           `json:"captcha_token"`
	Priority         int32             `json:"priority"`
	CreatedAt        uint64            `json:"created_at"`
	StartedAt        *uint64           `json:"started_at"`
	CompletedAt      *uint64           `json:"completed_at"`
	LastProgressAt   *uint64           `json:"last_progress_at"`
	Pinned           bool              `json:"pinned"`
	PackageID        *string           `json:"package_id"`
	RequestHeaders   map[string]string `json:"request_headers"`
	NetworkRoute     *NetworkRoute     `json:"network_route"`
	ThumbnailURL     *string           `json:"thumbnail_url"`
	ThumbnailData    *string           `json:"thumbnail_data"`
	// NetworkRetries conta as quedas de conexão seguidas desta execução (só em memória).
	NetworkRetries uint32 `json:"-"`
	// TorLimitRetries conta as trocas de circuito Tor por limite do host (só em memória).
	TorLimitRetries     uint32  `json:"-"`
	ChannelName         *string `json:"channel_name"`
	ChannelThumbnailURL *string `json:"channel_thumbnail_url"`
	Error               *string `json:"error"`
	ErrorKind           *string `json:"error_kind"`
	AutoTorOnLimit      bool    `json:"auto_tor_on_limit"`
	TorRequired         bool    `json:"tor_required"`
}

// AddRequest é o corpo de POST /downloads. SelectedChildren, numa pasta, são
// os sourceUrl que a interface marcou; vazio baixa a pasta inteira.
type AddRequest struct {
	URL              string   `json:"url"`
	DestDir          string   `json:"dest_dir"`
	Filename         *string  `json:"filename"`
	MaxRetries       *uint32  `json:"max_retries"`
	ParallelParts    *uint32  `json:"parallel_parts"`
	TorRequired      *bool    `json:"tor_required"`
	SelectedChildren []string `json:"selected_children"`
	SpeedLimitKib    *uint64  `json:"speed_limit_kib"`
	Priority         *int32   `json:"priority"`
	AutoTorOnLimit   *bool    `json:"auto_tor_on_limit"`
	// ExpectedHash, quando vem, vale mais que o hash do fragmento do link.
	ExpectedHash *ExpectedHash `json:"expected_hash"`
	// DuplicateAction diz o que fazer com um arquivo já baixado: ask (padrão), skip, rename ou always_download.
	DuplicateAction *string `json:"duplicate_action"`
}
