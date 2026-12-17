package models

// SecureSettings são as credenciais salvas por /config/secure: a chave da API
// do Nopecha (usada para resolver captcha) e a conta Terabox de um host.
type SecureSettings struct {
	NopechaAPIKey  *string               `json:"nopechaApiKey,omitempty"`
	TeraboxAccount *TeraboxAccountSecret `json:"teraboxAccount,omitempty"`
}

// TeraboxAccountSecret guarda login e cookies da conta Terabox; VerifiedAt é
// o instante (texto ISO) em que os cookies foram validados com o site.
type TeraboxAccountSecret struct {
	Email      string   `json:"email"`
	Password   string   `json:"password"`
	Cookies    []string `json:"cookies"`
	VerifiedAt *string  `json:"verifiedAt,omitempty"`
}

// RemoteAccessSettings configura o servidor de acesso remoto do Electron:
// Enabled liga, AllowLan permite ouvir na rede local (senão só 127.0.0.1),
// Username/Password exigem login e Port escolhe a porta (padrão 9786).
type RemoteAccessSettings struct {
	Enabled  bool   `json:"enabled"`
	AllowLan bool   `json:"allowLan"`
	Username string `json:"username"`
	Password string `json:"password"`
	Port     uint16 `json:"port"`
}

// DownloadListFilters guarda os filtros aplicados na lista de downloads
// (status, hosts e pacotes) para a interface reabrir com os mesmos filtros.
type DownloadListFilters struct {
	Statuses []string `json:"statuses"`
	Hosts    []string `json:"hosts"`
	Packages []string `json:"packages"`
}

// PublicSettings é tudo que a interface salva em /config/public: aparência
// (tema, idioma, fonte, zoom, cor, densidade), pasta de saída, limites da
// fila (simultâneos, retries, banda, partes paralelas), proxy/Tor, disco
// reservado, reconnect, ação pós-download, duplicados, acesso remoto,
// colunas/filtros salvos, interceptação, opções do YouTube e retries
// infinitos. Campos ausentes no JSON ficam com o valor zero do Go.
type PublicSettings struct {
	Theme                     string               `json:"theme"`
	Locale                    string               `json:"locale"`
	OutputDir                 string               `json:"outputDir"`
	MaxConcurrentDownloads    int                  `json:"maxConcurrentDownloads"`
	MaxRetriesPerDownload     uint32               `json:"maxRetriesPerDownload"`
	SpeedLimitKib             uint64               `json:"speedLimitKib"`
	ParallelPartsPerDownload  uint32               `json:"parallelPartsPerDownload"`
	FontSize                  uint32               `json:"fontSize"`
	FontFamily                string               `json:"fontFamily"`
	UiZoom                    float32              `json:"uiZoom"`
	NativeNotification        bool                 `json:"nativeNotification"`
	ClipboardMonitorEnabled   bool                 `json:"clipboardMonitorEnabled"`
	AccentColor               *string              `json:"accentColor,omitempty"`
	ProxyMode                 string               `json:"proxyMode"`
	ProxyHost                 string               `json:"proxyHost"`
	ProxyPort                 uint16               `json:"proxyPort"`
	ProxyUsername             *string              `json:"proxyUsername,omitempty"`
	ProxyPassword             *string              `json:"proxyPassword,omitempty"`
	StartTor                  bool                 `json:"startTor"`
	ReservedDiskMb            uint64               `json:"reservedDiskMb"`
	UseReconnectOnRateLimit   bool                 `json:"useReconnectOnRateLimit"`
	ReconnectMethod           string               `json:"reconnectMethod"`
	ReconnectCommand          string               `json:"reconnectCommand"`
	RouterIP                  string               `json:"routerIp"`
	PostDownloadAction        string               `json:"postDownloadAction"`
	PostDownloadActionTrigger string               `json:"postDownloadActionTrigger"`
	PostDownloadCommand       string               `json:"postDownloadCommand"`
	PostDownloadWebhookURL    string               `json:"postDownloadWebhookUrl"`
	AutoExtract               bool                 `json:"autoExtract"`
	PasswordList              []string             `json:"passwordList"`
	DuplicateAction           string               `json:"duplicateAction"`
	RemoteAccess              RemoteAccessSettings `json:"remoteAccess"`
	VisibleColumns            []string             `json:"visibleColumns"`
	LastFilters               DownloadListFilters  `json:"lastFilters"`
	UiDensity                 string               `json:"uiDensity"`
	InterceptMode             string               `json:"interceptMode"`
	InterceptMinSizeMb        uint64               `json:"interceptMinSizeMb"`
	InterceptMimeAllowlist    []string             `json:"interceptMimeAllowlist"`
	InterceptDomainBlocklist  []string             `json:"interceptDomainBlocklist"`
	InterceptAskBeforeAdd     bool                 `json:"interceptAskBeforeAdd"`
	OnboardingCompleted       bool                 `json:"onboardingCompleted"`
	YoutubeUseCookies         bool                 `json:"youtubeUseCookies"`
	YoutubeCookieBrowser      string               `json:"youtubeCookieBrowser"`
	YoutubeCookiesFile        string               `json:"youtubeCookiesFile"`
	YoutubeMergeFormat        string               `json:"youtubeMergeFormat"`
	YoutubeDownloadSubs       bool                 `json:"youtubeDownloadSubs"`
	YoutubeSubLangs           string               `json:"youtubeSubLangs"`
	YoutubeEmbedSubs          bool                 `json:"youtubeEmbedSubs"`
	YoutubeSplitChapters      bool                 `json:"youtubeSplitChapters"`
	YoutubeDownloadPack       bool                 `json:"youtubeDownloadPack"`
	InfiniteRetries           bool                 `json:"infiniteRetries"`
}
