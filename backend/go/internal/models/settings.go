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
	AccentColor               *string              `json:"accentColor"`
	ProxyMode                 string               `json:"proxyMode"`
	ProxyHost                 string               `json:"proxyHost"`
	ProxyPort                 uint16               `json:"proxyPort"`
	ProxyUsername             *string              `json:"proxyUsername"`
	ProxyPassword             *string              `json:"proxyPassword"`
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

// DefaultPublicSettings devolve as configurações padrão de um banco novo,
// iguais às de PublicSettings::default do Rust (models.rs). O handler usa
// isto quando a chave public_settings ainda não existe ou está corrompida,
// para quem instala o app pela primeira vez receber 200 com os padrões em vez
// de um erro 500. As listas vazias são slices não-nil para virarem [] no JSON
// (nil viraria null e quebraria o contrato com a interface).
func DefaultPublicSettings() PublicSettings {
	return PublicSettings{
		Theme: "light", Locale: "pt-BR", OutputDir: "~/Downloads",
		MaxConcurrentDownloads: 3, MaxRetriesPerDownload: 3,
		SpeedLimitKib: 0, ParallelPartsPerDownload: 4,
		FontSize: 14, FontFamily: "Inter", UiZoom: 1.0,
		NativeNotification: true, ClipboardMonitorEnabled: false,
		ProxyMode: "none", ProxyHost: "", ProxyPort: 0,
		StartTor: false, ReservedDiskMb: 500,
		UseReconnectOnRateLimit: false, ReconnectMethod: "none",
		ReconnectCommand: "", RouterIP: "",
		PostDownloadAction: "none", PostDownloadActionTrigger: "queue_empty",
		PostDownloadCommand: "", PostDownloadWebhookURL: "",
		AutoExtract: true, PasswordList: []string{}, DuplicateAction: "ask",
		RemoteAccess:             defaultRemoteAccess(),
		VisibleColumns:           defaultVisibleColumns(),
		LastFilters:              defaultLastFilters(),
		UiDensity:                "comfortable",
		InterceptMode:            "off",
		InterceptMinSizeMb:       1,
		InterceptMimeAllowlist:   defaultInterceptMimeAllowlist(),
		InterceptDomainBlocklist: []string{},
		InterceptAskBeforeAdd:    false,
		OnboardingCompleted:      false,
		YoutubeUseCookies:        true,
		YoutubeCookieBrowser:     "chrome",
		YoutubeCookiesFile:       "",
		YoutubeMergeFormat:       "mp4",
		YoutubeDownloadSubs:      false,
		YoutubeSubLangs:          "pt,en",
		YoutubeEmbedSubs:         false,
		YoutubeSplitChapters:     false,
		YoutubeDownloadPack:      false,
		InfiniteRetries:          false,
	}
}

// defaultRemoteAccess monta o acesso remoto padrão: desligado, só em
// loopback, usuário gdownloader, senha vazia e porta 9786.
func defaultRemoteAccess() RemoteAccessSettings {
	return RemoteAccessSettings{Enabled: false, AllowLan: false, Username: "gdownloader", Password: "", Port: 9786}
}

// defaultVisibleColumns devolve as colunas visíveis na ordem padrão da lista
// de downloads (status, nome, tamanho, progresso, velocidade, ETA, host,
// pacote, adicionado, concluído e hash).
func defaultVisibleColumns() []string {
	return []string{"status", "name", "size", "progress", "speed", "eta", "host", "package", "added", "completed", "hash"}
}

// defaultLastFilters devolve os filtros salvos vazios, com slices não-nil
// para o JSON sair como [] e não null.
func defaultLastFilters() DownloadListFilters {
	return DownloadListFilters{Statuses: []string{}, Hosts: []string{}, Packages: []string{}}
}

// defaultInterceptMimeAllowlist devolve os tipos MIME que a interceptação
// aceita por padrão (compactados, binário, vídeo, áudio e PDF).
func defaultInterceptMimeAllowlist() []string {
	return []string{
		"application/zip", "application/x-rar", "application/x-7z-compressed",
		"application/octet-stream", "video/", "audio/", "application/pdf",
	}
}
