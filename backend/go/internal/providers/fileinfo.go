package providers

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/engine"
	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers/sites"
	"gdownloader-go/internal/tools/config"
)

// infoFetcher lê nome, tamanho e filhos de um link. client leva o proxy/Tor das configurações (nil =
// conexão direta); database serve ao YouTube, que lê as configurações dele.
type infoFetcher func(ctx context.Context, client *http.Client, database *sql.DB, rawURL string) (models.FileInfo, error)

// siteInfo adapta um site que tem FileInfo(ctx, client, url, apiBase) para infoFetcher.
func siteInfo(read func(context.Context, *http.Client, string, string) (models.FileInfo, error)) infoFetcher {
	return func(ctx context.Context, client *http.Client, _ *sql.DB, rawURL string) (models.FileInfo, error) {
		return read(ctx, client, rawURL, "")
	}
}

// infoFetchers diz como ler o link de cada site. Link de site fora da lista é um download direto.
var infoFetchers = map[string]infoFetcher{
	"Gofile":           siteInfo(sites.GofileProvider{}.FileInfo),
	"PixelDrain":       siteInfo(sites.PixelDrainProvider{}.FileInfo),
	"MediaFire":        siteInfo(sites.MediaFireProvider{}.FileInfo),
	"Google Drive":     siteInfo(sites.GDriveProvider{}.FileInfo),
	"OneDrive":         siteInfo(sites.SharePointProvider{}.FileInfo),
	"Mega":             siteInfo(sites.MegaProvider{}.FileInfo),
	"Katfile":          siteInfo(sites.KatfileProvider{}.FileInfo),
	"Send.now":         siteInfo(sites.SendNowProvider{}.FileInfo),
	"1Fichier":         siteInfo(sites.FichierProvider{}.FileInfo),
	"Rapidgator":       siteInfo(sites.RapidgatorProvider{}.FileInfo),
	"Transfer.it":      siteInfo(sites.TransferItProvider{}.FileInfo),
	"BRFiles":          siteInfo(sites.BrfilesProvider{}.FileInfo),
	"BRUpload":         siteInfo(sites.BruploadProvider{}.FileInfo),
	"MoonDL":           siteInfo(sites.MoonDLProvider{}.FileInfo),
	"Drime":            siteInfo(sites.DrimeProvider{}.FileInfo),
	"Internet Archive": siteInfo(sites.ArchiveProvider{}.FileInfo),
	"pCloud": func(ctx context.Context, _ *http.Client, _ *sql.DB, rawURL string) (models.FileInfo, error) {
		return sites.PCloudFileInfo(ctx, rawURL)
	},
	"Terabox": func(ctx context.Context, _ *http.Client, _ *sql.DB, rawURL string) (models.FileInfo, error) {
		return sites.TeraboxProvider{}.FileInfo(ctx, rawURL)
	},
	"AkiraBox": func(ctx context.Context, _ *http.Client, _ *sql.DB, rawURL string) (models.FileInfo, error) {
		return sites.AkiraboxProvider{}.FileInfo(ctx, rawURL)
	},
	"YouTube": youtubeInfo,
}

// FileInfo atende GET /file-info?url=...: o nome, o tamanho e (em pasta) os arquivos de um link, para
// o Capturador de Links mostrar antes de baixar. A resposta fica guardada no cache local.
func FileInfo(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	rawURL := r.URL.Query().Get("url")
	if strings.TrimSpace(rawURL) == "" {
		writeError(w, http.StatusBadRequest, "url obrigatório")
		return
	}
	name := sites.DetectProviderName(rawURL)
	if name == "" {
		writeError(w, http.StatusBadRequest, "URL não reconhecida")
		return
	}
	client := fileInfoClient(database)
	fetch, known := infoFetchers[name]
	if !known {
		fetch = directInfo
	}
	info, err := fetch(r.Context(), client, database, rawURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, engine.PrettifyError(err.Error()))
		return
	}
	providerID := sites.ProviderID(name)
	_ = db.SaveCachedFileInfo(database, rawURL, providerID, info.Filename, info.Size, info.DurationSecs, info.MimeType, info.IsFolder, info.Children, info.ThumbnailURL, info.ChannelName, info.ChannelThumbnailURL)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"name":                info.Filename,
		"size":                info.Size,
		"durationSecs":        info.DurationSecs,
		"mimeType":            info.MimeType,
		"isFolder":            info.IsFolder,
		"children":            info.Children,
		"thumbnailUrl":        info.ThumbnailURL,
		"channelName":         info.ChannelName,
		"channelThumbnailUrl": info.ChannelThumbnailURL,
	})
}

// youtubeInfo lê o vídeo, a playlist ou o canal pelo yt-dlp, com as configurações do app (cookies,
// proxy...) e a miniatura do canal que já estava no cache.
func youtubeInfo(_ context.Context, _ *http.Client, database *sql.DB, rawURL string) (models.FileInfo, error) {
	ctx := sites.DefaultDownloadContext()
	if database != nil {
		if settings, err := db.LoadPublicSettings(database); err == nil {
			ctx = sites.DownloadContextFromSettings(settings)
		}
		if cached, err := db.LoadCachedFileInfo(database, rawURL); err == nil && cached != nil {
			ctx.CachedChannelThumbnailURL = cached.ChannelThumbnailURL
		}
	}
	return sites.YouTubeProvider{}.InfoFor(rawURL, &ctx)
}

// fileInfoClient devolve o cliente HTTP das consultas de link: o proxy ou o Tor escolhido nas
// configurações (o mesmo dos downloads), para o site não ver o IP real do usuário. nil quando a
// conexão é direta ou as configurações não puderam ser lidas.
func fileInfoClient(database *sql.DB) *http.Client {
	settings, err := db.LoadPublicSettings(database)
	if err != nil {
		return nil
	}
	proxyURL, err := config.ProxyURL(settings)
	if err != nil || proxyURL == nil {
		return nil
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	return &http.Client{Transport: transport, Timeout: 90 * time.Second}
}
