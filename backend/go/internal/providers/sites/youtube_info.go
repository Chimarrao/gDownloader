package sites

import (
	"fmt"
	"strings"

	"gdownloader-go/internal/models"
)

// FileInfo descreve o link sem as configurações do usuário (mescla em mp4, sem cookies).
func (p YouTubeProvider) FileInfo(rawURL string) (models.FileInfo, error) {
	return p.InfoFor(rawURL, nil)
}

// FileInfoWithContext descreve o link usando as configurações (proxy, cookies, formato de mescla).
func (p YouTubeProvider) FileInfoWithContext(rawURL string, ctx DownloadContext) (models.FileInfo, error) {
	return p.InfoFor(rawURL, &ctx)
}

// InfoFor lê o link pelo yt-dlp e devolve o que o Capturador e o Add mostram: um vídeo (com a
// lista de formatos como filhos), ou uma playlist ou canal (com um filho por vídeo).
func (p YouTubeProvider) InfoFor(rawURL string, dctx *DownloadContext) (models.FileInfo, error) {
	clean := cleanURL(rawURL)
	isPlaylist := isPlaylistLink(clean)
	isChannel := !isPlaylist && isChannelURL(clean)
	if isPlaylist || isChannel {
		return playlistInfo(rawURL, clean, isChannel, dctx)
	}
	return videoInfo(clean, dctx)
}

// isPlaylistLink diz se o link é de uma playlist. Um link de vídeo que só carrega "&list=" (um
// vídeo aberto dentro de uma playlist) é o vídeo, não a playlist inteira.
func isPlaylistLink(clean string) bool {
	if strings.Contains(strings.ToLower(clean), "/playlist") {
		return true
	}
	if !strings.Contains(clean, "list=") {
		return false
	}
	parsed := ParseURL(clean)
	if parsed == nil {
		return true
	}
	isVideo := parsed.Query().Get("v") != "" || strings.Contains(strings.ToLower(parsed.Path), "/shorts/")
	return !isVideo
}

// playlistInfo lê uma playlist ou canal: um filho por vídeo público, na ordem do YouTube.
func playlistInfo(rawURL, clean string, isChannel bool, dctx *DownloadContext) (models.FileInfo, error) {
	var limit *uint32
	if isChannel {
		limit = channelLimit(rawURL)
	}
	info, err := infoWithCookiesRetry(clean, true, limit, dctx)
	if err != nil {
		return models.FileInfo{}, err
	}
	var entries []YtdlpEntry
	if info.Entries != nil {
		entries = *info.Entries
	}
	var children []models.FileChildInfo
	seen := map[string]bool{}
	for _, entry := range entries {
		child, ok := playlistChild(entry, isChannel)
		// Uma playlist pode repetir o mesmo vídeo; ele aparece (e baixa) uma vez só.
		if !ok || seen[*child.SourceURL] {
			continue
		}
		seen[*child.SourceURL] = true
		children = append(children, child)
	}
	title, mime := "YouTube Playlist", "application/vnd.youtube.playlist"
	if isChannel {
		title, mime = "YouTube Channel", "application/vnd.youtube.channel"
	}
	if len(children) == 0 {
		if isChannel {
			return models.FileInfo{}, fmt.Errorf("Canal do YouTube sem videos publicos acessiveis")
		}
		return models.FileInfo{}, fmt.Errorf("Playlist do YouTube sem videos acessiveis")
	}
	name := title
	if info.Title != nil && *info.Title != "" {
		name = *info.Title
	}
	return models.FileInfo{
		Filename: SanitizeFilename(name, title),
		MimeType: strPtr(mime),
		IsFolder: true,
		Children: &children,
	}, nil
}

// playlistChild converte um vídeo da playlist em filho do /file-info. Em canal, vídeo privado,
// removido ou só para membros fica de fora.
func playlistChild(entry YtdlpEntry, isChannel bool) (models.FileChildInfo, bool) {
	if isChannel && !isPublicEntry(entry) {
		return models.FileChildInfo{}, false
	}
	source := playlistEntryURL(entry)
	if source == nil {
		return models.FileChildInfo{}, false
	}
	title := "Video"
	if entry.Title != nil && *entry.Title != "" {
		title = *entry.Title
	}
	var path *string
	if entry.ID != nil && *entry.ID != "" {
		path = entry.ID
	}
	return models.FileChildInfo{
		Filename:        SanitizeFilename(title, "Video"),
		MimeType:        strPtr("video/*"),
		Path:            path,
		SourceURL:       source,
		BytesDownloaded: u64Ptr(0),
		SpeedBps:        u64Ptr(0),
		EtaSecs:         u64Ptr(0),
		Status:          statusPtr(models.StatusPending),
	}, true
}

// videoInfo lê um vídeo: nome com a extensão da mescla, duração, miniatura, canal e formatos.
func videoInfo(clean string, dctx *DownloadContext) (models.FileInfo, error) {
	info, err := infoWithCookiesRetry(clean, false, nil, dctx)
	if err != nil {
		return models.FileInfo{}, err
	}
	title := "YouTube Video"
	if info.Title != nil && *info.Title != "" {
		title = *info.Title
	}
	mergeFormat := "mp4"
	if dctx != nil {
		if chosen := normalizeMergeFormat(dctx.YoutubeMergeFormat); chosen != nil {
			mergeFormat = *chosen
		}
	}
	var duration uint64
	if info.Duration != nil && *info.Duration > 0 {
		duration = uint64(*info.Duration + 0.5)
	}
	var formats []YtdlpFormat
	if info.Formats != nil {
		formats = *info.Formats
	}
	children := buildFormatChildren(clean, formats, duration)
	var largest uint64
	for _, child := range children {
		largest = max(largest, child.Size)
	}
	result := models.FileInfo{
		Filename:            SanitizeFilename(title, "YouTube Video") + "." + mergeFormat,
		Size:                largest,
		MimeType:            strPtr("video/*"),
		Children:            &children,
		ThumbnailURL:        info.Thumbnail,
		ChannelName:         info.Uploader,
		ChannelThumbnailURL: channelThumbnail(info, dctx),
	}
	if duration > 0 {
		result.DurationSecs = &duration
	}
	return result, nil
}

// channelThumbnail é o avatar do canal: reaproveita o que já está em cache (evita uma chamada
// cara ao yt-dlp) e só busca quando não há.
func channelThumbnail(info *YtdlpInfo, dctx *DownloadContext) *string {
	if dctx != nil && dctx.CachedChannelThumbnailURL != nil && *dctx.CachedChannelThumbnailURL != "" {
		return dctx.CachedChannelThumbnailURL
	}
	if info.ChannelID == nil || *info.ChannelID == "" {
		return nil
	}
	if channel := readChannelInfo(*info.ChannelID); channel != nil {
		return channel.Thumbnail
	}
	return nil
}

// isPublicEntry reconhece um vídeo de canal que qualquer pessoa pode ver.
func isPublicEntry(entry YtdlpEntry) bool {
	title := ""
	if entry.Title != nil {
		title = strings.ToLower(*entry.Title)
	}
	for _, blocked := range []string{"private video", "deleted video", "unavailable", "members-only", "members only"} {
		if strings.Contains(title, blocked) {
			return false
		}
	}
	return playlistEntryURL(entry) != nil
}
