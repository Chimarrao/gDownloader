package models

// FileInfo é a resposta de /file-info (e o que os providers preenchem ao
// analisar um link): nome, tamanho em bytes (0 quando o servidor não informa),
// duração de mídia, MIME, se é pasta, os filhos quando é pasta, miniatura e
// dados do canal para YouTube.
type FileInfo struct {
	Filename            string           `json:"filename"`
	Size                uint64           `json:"size"`
	DurationSecs        *uint64          `json:"durationSecs,omitempty"`
	MimeType            *string          `json:"mimeType,omitempty"`
	IsFolder            bool             `json:"isFolder"`
	Children            *[]FileChildInfo `json:"children,omitempty"`
	ThumbnailURL        *string          `json:"thumbnailUrl,omitempty"`
	ChannelName         *string          `json:"channelName,omitempty"`
	ChannelThumbnailURL *string          `json:"channelThumbnailUrl,omitempty"`
}

// HistoryItem é uma linha do histórico de downloads concluídos: URL, título,
// host, miniatura, data, formato e, quando o backend gravou, o caminho final
// e o sha256 do arquivo.
type HistoryItem struct {
	ID         string  `json:"id"`
	URL        string  `json:"url"`
	Title      string  `json:"title"`
	Host       string  `json:"host"`
	Thumbnail  string  `json:"thumbnail"`
	Date       string  `json:"date"`
	FormatID   string  `json:"formatId"`
	OutputPath *string `json:"outputPath,omitempty"`
	Sha256Hash *string `json:"sha256Hash,omitempty"`
}

// Package é um grupo (pacote) de downloads criado pela interface: nome, cor,
// comentário opcional, pasta de destino própria opcional, prioridade e data
// de criação em segundos Unix.
type Package struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Color           string  `json:"color"`
	Comment         *string `json:"comment,omitempty"`
	DestDirOverride *string `json:"destDirOverride,omitempty"`
	Priority        int32   `json:"priority"`
	CreatedAt       uint64  `json:"createdAt"`
}

// ApiError é o corpo de erro da API ({"error": "..."}). Duplicate existe para
// o aviso de link repetido: no Rust ele leva o objeto DuplicateDownload
// inteiro (id, nome, caminho), mas aqui ainda é só um texto opcional.
type ApiError struct {
	Error     string  `json:"error"`
	Duplicate *string `json:"duplicate,omitempty"`
}

// LegacyConfigMigration é uma linha de legacy_config_migrations: Version
// identifica a migração antiga, Name é o rótulo legível e AppliedAt é o
// segundo Unix em que ela foi registrada.
type LegacyConfigMigration struct {
	Version   int64  `json:"version"`
	Name      string `json:"name"`
	AppliedAt uint64 `json:"appliedAt"`
}

// CachedFileInfo é a resposta de /file-info guardada no cache do banco: URL
// original, provider, nome, tamanho, duração, MIME, pasta/filhos, miniatura e
// canal, mais o instante em que foi salva (CachedAt) e a última conferência
// (LastCheckedAt), ambos em segundos Unix.
type CachedFileInfo struct {
	URL                 string           `json:"url"`
	ProviderID          string           `json:"providerId"`
	Name                string           `json:"name"`
	Size                uint64           `json:"size"`
	DurationSecs        *uint64          `json:"durationSecs,omitempty"`
	MimeType            *string          `json:"mimeType,omitempty"`
	IsFolder            bool             `json:"isFolder"`
	Children            *[]FileChildInfo `json:"children,omitempty"`
	ThumbnailURL        *string          `json:"thumbnailUrl,omitempty"`
	ChannelName         *string          `json:"channelName,omitempty"`
	ChannelThumbnailURL *string          `json:"channelThumbnailUrl,omitempty"`
	CachedAt            uint64           `json:"cachedAt"`
	LastCheckedAt       *uint64          `json:"lastCheckedAt,omitempty"`
}

// DownloadEvent é uma linha de download_events: Id, DownloadID, Kind (tipo do
// evento), Message e CreatedAt em segundos Unix. A interface lê para mostrar o
// histórico de eventos de um download.
type DownloadEvent struct {
	ID         int64  `json:"id"`
	DownloadID string `json:"downloadId"`
	Kind       string `json:"kind"`
	Message    string `json:"message"`
	CreatedAt  uint64 `json:"createdAt"`
}

// ArchivePassword é uma senha usada para extrair arquivos compactados:
// Password, quantas vezes funcionou (SuccessCount), quando foi usada por
// último (LastUsedAt) e Source, a origem da senha (usuário, lista ou padrão).
type ArchivePassword struct {
	Password     string  `json:"password"`
	SuccessCount uint64  `json:"successCount"`
	LastUsedAt   *uint64 `json:"lastUsedAt,omitempty"`
	Source       string  `json:"source"`
}

// InterceptHistoryItem é uma captura registrada pela interceptação de rede:
// URL, nome do arquivo, MIME, tamanho, status e quando foi vista (CreatedAt em
// segundos Unix); /intercept/history lista esses itens.
type InterceptHistoryItem struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Filename  string `json:"filename"`
	MimeType  string `json:"mimeType"`
	Size      uint64 `json:"size"`
	Status    string `json:"status"`
	CreatedAt uint64 `json:"createdAt"`
}
