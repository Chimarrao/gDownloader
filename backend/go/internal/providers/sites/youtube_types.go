package sites

import (
	"strings"

	"gdownloader-go/internal/models"
)

// SyntheticProgressTotal é o "tamanho" da barra de progresso do YouTube. O yt-dlp baixa vídeo e
// áudio em arquivos separados e depois mescla; somar bytes reais daria uma barra que volta
// atrás. Então o progresso vai de 0 a 10.000 em fases (ver youtube_progress.go) e a interface
// reconhece esse total para mostrar a porcentagem.
const SyntheticProgressTotal uint64 = 10_000

// YtdlpInfo é o que o yt-dlp -J devolve sobre um vídeo, playlist ou canal (só os campos usados).
type YtdlpInfo struct {
	ID         *string        `json:"id"`
	Title      *string        `json:"title"`
	Thumbnail  *string        `json:"thumbnail"`
	Duration   *float64       `json:"duration"`
	WebpageURL *string        `json:"webpage_url"`
	Entries    *[]YtdlpEntry  `json:"entries"`
	Formats    *[]YtdlpFormat `json:"formats"`
	Uploader   *string        `json:"uploader"`
	ChannelID  *string        `json:"channel_id"`
}

// YtdlpChannelInfo é a resposta da consulta ao canal, usada só para o avatar.
type YtdlpChannelInfo struct {
	Thumbnail *string `json:"thumbnail"`
	Title     *string `json:"title"`
}

// YtdlpEntry é um vídeo dentro de uma playlist ou canal (leitura rápida, sem formatos).
type YtdlpEntry struct {
	ID         *string  `json:"id"`
	Title      *string  `json:"title"`
	URL        *string  `json:"url"`
	WebpageURL *string  `json:"webpage_url"`
	Duration   *float64 `json:"duration"`
	Thumbnail  *string  `json:"thumbnail"`
}

// YtdlpFormat é um formato de mídia do vídeo (uma resolução, ou só áudio).
type YtdlpFormat struct {
	FormatID       *string  `json:"format_id"`
	Ext            *string  `json:"ext"`
	Resolution     *string  `json:"resolution"`
	Width          *uint64  `json:"width"`
	Height         *uint64  `json:"height"`
	FPS            *float64 `json:"fps"`
	Filesize       *uint64  `json:"filesize"`
	FilesizeApprox *uint64  `json:"filesize_approx"`
	VCodec         *string  `json:"vcodec"`
	ACodec         *string  `json:"acodec"`
	TBR            *float64 `json:"tbr"`
	FormatNote     *string  `json:"format_note"`
}

// DownloadContext reúne as configurações que mudam como o yt-dlp roda: proxy, cookies do
// YouTube, formato de mescla, legendas, capítulos e Pack. Vem das configurações públicas.
type DownloadContext struct {
	DbPath                    *string
	ProxyMode                 string
	ProxyHost                 string
	ProxyPort                 uint16
	ProxyUsername             *string
	ProxyPassword             *string
	YoutubeUseCookies         bool
	YoutubeCookieBrowser      string
	YoutubeCookiesFile        string
	YoutubeMergeFormat        string
	YoutubeDownloadSubs       bool
	YoutubeSubLangs           string
	YoutubeEmbedSubs          bool
	YoutubeSplitChapters      bool
	YoutubeDownloadPack       bool
	RequestHeaders            map[string]string
	CachedChannelThumbnailURL *string
}

// DefaultDownloadContext é o contexto sem configuração nenhuma: sem proxy, sem cookies, mescla
// em mp4, legendas em português e inglês.
func DefaultDownloadContext() DownloadContext {
	return DownloadContext{
		ProxyMode:            "none",
		YoutubeMergeFormat:   "mp4",
		YoutubeSubLangs:      "pt,en",
		YoutubeCookieBrowser: "chrome",
		RequestHeaders:       make(map[string]string),
	}
}

// DownloadContextFromSettings monta o contexto a partir das configurações públicas do app.
// O /file-info e o motor de download usam o mesmo, para ler e baixar com a mesma sessão.
func DownloadContextFromSettings(pub models.PublicSettings) DownloadContext {
	ctx := DefaultDownloadContext()
	ctx.ProxyMode = pub.ProxyMode
	ctx.ProxyHost = pub.ProxyHost
	ctx.ProxyPort = pub.ProxyPort
	ctx.ProxyUsername = pub.ProxyUsername
	ctx.ProxyPassword = pub.ProxyPassword
	ctx.YoutubeUseCookies = pub.YoutubeUseCookies
	ctx.YoutubeCookieBrowser = pub.YoutubeCookieBrowser
	ctx.YoutubeCookiesFile = pub.YoutubeCookiesFile
	ctx.YoutubeMergeFormat = pub.YoutubeMergeFormat
	ctx.YoutubeDownloadSubs = pub.YoutubeDownloadSubs
	ctx.YoutubeSubLangs = pub.YoutubeSubLangs
	ctx.YoutubeEmbedSubs = pub.YoutubeEmbedSubs
	ctx.YoutubeSplitChapters = pub.YoutubeSplitChapters
	ctx.YoutubeDownloadPack = pub.YoutubeDownloadPack
	return ctx
}

// YouTubeProgressUpdate é um aviso de progresso do yt-dlp. Os bytes são sintéticos (de 0 a
// SyntheticProgressTotal); os campos Child dizem a fase ("Baixando vídeo", "Mesclando
// arquivos"...) e a velocidade daquela fase.
type YouTubeProgressUpdate struct {
	BytesDownloaded      uint64
	TotalBytes           uint64
	ChildPath            *string
	ChildFilename        *string
	ChildBytesDownloaded *uint64
	ChildTotalBytes      *uint64
	ChildSpeedBps        *uint64
	ChildEtaSecs         *uint64
}

// blank diz se o texto é vazio ou só espaços.
func blank(text string) bool { return strings.TrimSpace(text) == "" }
