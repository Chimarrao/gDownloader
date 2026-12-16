package engine

// FileChild é um arquivo dentro de uma pasta. O JSON é camelCase porque o
// Rust marca FileChildInfo com rename_all = "camelCase", mesmo dentro do
// download que no topo é snake_case.
type FileChild struct {
	Filename        string  `json:"filename"`
	Size            uint64  `json:"size"`
	MimeType        *string `json:"mimeType"`
	IsFolder        bool    `json:"isFolder"`
	Path            *string `json:"path"`
	SourceURL       *string `json:"sourceUrl"`
	BytesDownloaded *uint64 `json:"bytesDownloaded"`
	SpeedBps        *uint64 `json:"speedBps"`
	EtaSecs         *uint64 `json:"etaSecs"`
	Status          *string `json:"status"`
}

// ExpectedHash é o hash que o arquivo precisa ter ao terminar.
// O algoritmo sai em snake_case (sha256), como o enum do Rust.
type ExpectedHash struct {
	Algorithm string `json:"algorithm"`
	Value     string `json:"value"`
}

// NetworkRoute é o caminho de rede de um download (direto, proxy ou Tor).
// Os nomes são camelCase, como DownloadNetworkRoute no Rust.
// O motor não liga o Tor: só guarda a rota que o usuário já escolheu.
type NetworkRoute struct {
	Mode            string  `json:"mode"`
	Isolated        bool    `json:"isolated"`
	ProxyHost       string  `json:"proxyHost"`
	ProxyPort       uint16  `json:"proxyPort"`
	ProxyUsername   *string `json:"proxyUsername"`
	ProxyPassword   *string `json:"proxyPassword"`
	ExitIP          *string `json:"exitIp"`
	ExitCountry     *string `json:"exitCountry"`
	ExitCountryCode *string `json:"exitCountryCode"`
	CircuitChanges  uint32  `json:"circuitChanges"`
	LastCheckedAt   *uint64 `json:"lastCheckedAt"`
}
