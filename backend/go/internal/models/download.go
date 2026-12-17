package models

// DownloadStatus é o estado do download em snake_case, igual ao que o Rust
// grava no SQLite e envia no WebSocket; a interface usa esses textos em
// filtros e contadores da lista.
type DownloadStatus string

const (
	// StatusPending: na fila, aguardando uma vaga de download ou um retry.
	StatusPending DownloadStatus = "pending"
	// StatusDownloading: transferindo bytes agora.
	StatusDownloading DownloadStatus = "downloading"
	// StatusVerifying: terminou de baixar e confere hash/integridade no disco.
	StatusVerifying DownloadStatus = "verifying"
	// StatusPaused: pausado pelo usuário (inclusive pause-all); pode retomar.
	StatusPaused DownloadStatus = "paused"
	// StatusComplete: baixou e passou na verificação; é o estado de concluído.
	StatusComplete DownloadStatus = "complete"
	// StatusCorrupted: o arquivo baixado não bateu com o hash esperado e não
	// entra em retry automático.
	StatusCorrupted DownloadStatus = "corrupted"
	// StatusError: falhou de vez (link inválido, permissão, disco etc.); o
	// motivo fica no campo Error.
	StatusError DownloadStatus = "error"
	// StatusCancelled: cancelado pelo usuário antes de terminar.
	StatusCancelled DownloadStatus = "cancelled"
	// StatusRateLimited: o servidor pediu espera; o download volta em RetryAt.
	StatusRateLimited DownloadStatus = "rate_limited"
	// StatusWaitingCaptcha: precisa que o usuário resolva um captcha na
	// interface; volta quando o token chegar em /captcha/submit.
	StatusWaitingCaptcha DownloadStatus = "waiting_captcha"
	// StatusDiskFull: não há espaço em disco; fica parado até liberar espaço.
	StatusDiskFull DownloadStatus = "disk_full"
)

// HashAlgorithm identifica o algoritmo do hash esperado. Os valores são os
// mesmos nomes minúsculos que podem aparecer no fragmento da URL (#sha256=...).
type HashAlgorithm string

const (
	// HashAlgoMd5 identifica um MD5 hexadecimal de 32 caracteres.
	HashAlgoMd5 HashAlgorithm = "md5"
	// HashAlgoSha1 identifica um SHA-1 hexadecimal de 40 caracteres.
	HashAlgoSha1 HashAlgorithm = "sha1"
	// HashAlgoSha256 identifica um SHA-256 hexadecimal de 64 caracteres, o
	// mais comum nos links.
	HashAlgoSha256 HashAlgorithm = "sha256"
	// HashAlgoCrc32 identifica um CRC-32 hexadecimal de 8 caracteres.
	HashAlgoCrc32 HashAlgorithm = "crc32"
)

// ExpectedHash é o hash que o arquivo final precisa ter: Algorithm escolhe o
// cálculo (md5, sha1, sha256 ou crc32) e Value é o hexadecimal esperado.
type ExpectedHash struct {
	Algorithm HashAlgorithm `json:"algorithm"`
	Value     string        `json:"value"`
}

// Download descreve um download completo como a API o expõe: identificação e
// provedor, nome/tamanho/destino, progresso e tempos, retry e limites,
// captcha, erro, pacote, cabeçalhos, rota de rede, miniatura/canal e as flags
// de Tor. Os campos usam camelCase no JSON, exceto PackageID que precisa sair
// como "package_id" (contrato com a interface para agrupar/desagrupar).
type Download struct {
	ID                  string                `json:"id"`
	URL                 string                `json:"url"`
	Provider            string                `json:"provider"`
	IdentityKey         string                `json:"identityKey"`
	Filename            string                `json:"filename"`
	Size                uint64                `json:"size"`
	DestPath            string                `json:"destPath"`
	Status              DownloadStatus        `json:"status"`
	BytesDownloaded     uint64                `json:"bytesDownloaded"`
	SpeedBps            uint64                `json:"speedBps"`
	EtaSecs             uint64                `json:"etaSecs"`
	DurationSecs        *uint64               `json:"durationSecs,omitempty"`
	IsFolder            bool                  `json:"isFolder"`
	Children            *[]FileChildInfo      `json:"children,omitempty"`
	RetryCount          uint32                `json:"retryCount"`
	MaxRetries          uint32                `json:"maxRetries"`
	SpeedLimitKib       uint64                `json:"speedLimitKib"`
	ParallelParts       uint32                `json:"parallelParts"`
	SelectedChildren    *[]string             `json:"selectedChildren,omitempty"`
	ExpectedHashValue   *ExpectedHash         `json:"expectedHash,omitempty"`
	RetryAt             *uint64               `json:"retryAt,omitempty"`
	CaptchaType         *string               `json:"captchaType,omitempty"`
	CaptchaSitekey      *string               `json:"captchaSitekey,omitempty"`
	CaptchaPageURL      *string               `json:"captchaPageUrl,omitempty"`
	CaptchaToken        *string               `json:"captchaToken,omitempty"`
	Error               *string               `json:"error,omitempty"`
	ErrorKind           *string               `json:"errorKind,omitempty"`
	Priority            int32                 `json:"priority"`
	CreatedAt           uint64                `json:"createdAt"`
	StartedAt           *uint64               `json:"startedAt,omitempty"`
	CompletedAt         *uint64               `json:"completedAt,omitempty"`
	LastProgressAt      *uint64               `json:"lastProgressAt,omitempty"`
	Pinned              bool                  `json:"pinned"`
	PackageID           *string               `json:"package_id"`
	RequestHeaders      *map[string]string    `json:"requestHeaders,omitempty"`
	NetworkRoute        *DownloadNetworkRoute `json:"networkRoute,omitempty"`
	ThumbnailURL        *string               `json:"thumbnailUrl,omitempty"`
	ThumbnailData       *string               `json:"thumbnailData,omitempty"`
	ChannelName         *string               `json:"channelName,omitempty"`
	ChannelThumbnailURL *string               `json:"channelThumbnailUrl,omitempty"`
	AutoTorOnLimit      bool                  `json:"autoTorOnLimit"`
}

// DownloadNetworkRoute registra por onde o download sai: Mode ("tor" usa o
// SOCKS do Tor; outro valor segue direto), Isolated (SOCKS autenticado só
// para este download), Proxy* (endereço, porta e credenciais do proxy) e
// Exit*/CircuitChanges/LastCheckedAt (último IP e país vistos na saída e
// quantas vezes o circuito Tor já mudou).
type DownloadNetworkRoute struct {
	Mode            string  `json:"mode"`
	Isolated        bool    `json:"isolated"`
	ProxyHost       string  `json:"proxyHost"`
	ProxyPort       uint16  `json:"proxyPort"`
	ProxyUsername   *string `json:"proxyUsername,omitempty"`
	ProxyPassword   *string `json:"proxyPassword,omitempty"`
	ExitIP          *string `json:"exitIp,omitempty"`
	ExitCountry     *string `json:"exitCountry,omitempty"`
	ExitCountryCode *string `json:"exitCountryCode,omitempty"`
	CircuitChanges  uint32  `json:"circuitChanges"`
	LastCheckedAt   *uint64 `json:"lastCheckedAt,omitempty"`
}

// FileChildInfo é um arquivo ou subpasta dentro de uma pasta listada pelo
// host: nome, tamanho, MIME, caminho relativo e, depois que o download do
// item começa, o progresso individual (bytes, velocidade, ETA e status).
type FileChildInfo struct {
	Filename        string          `json:"filename"`
	Size            uint64          `json:"size"`
	MimeType        *string         `json:"mimeType,omitempty"`
	IsFolder        bool            `json:"isFolder"`
	Path            *string         `json:"path,omitempty"`
	SourceURL       *string         `json:"sourceUrl,omitempty"`
	BytesDownloaded *uint64         `json:"bytesDownloaded,omitempty"`
	SpeedBps        *uint64         `json:"speedBps,omitempty"`
	EtaSecs         *uint64         `json:"etaSecs,omitempty"`
	Status          *DownloadStatus `json:"status,omitempty"`
}
