// Package providers é a camada HTTP dos sites de download: lista os sites, detecta de qual
// site é um link, devolve nome e tamanho de um arquivo (/file-info) e mantém o cache dessas
// respostas. A lógica de cada site (reconhecer o link, resolver o endereço real) fica em
// providers/sites; aqui só entram as rotas e o encaixe com o banco.
package providers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers/sites"
	"gdownloader-go/internal/tools/config"
)

type urlQuery struct {
	URL string `json:"url"`
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// Provider detection helpers — portado de providers/mod.rs detect_provider
// Simple host-based detection to mirror Rust priority.
// accountStateForProvider (8 linhas) implementa accountStateForProvider (8 linhas) no pacote providers, conforme o contrato de handler.go.
func accountStateForProvider(providerName string, secure models.SecureSettings) *ProviderAccountState {
	if providerName == "Terabox" && secure.TeraboxAccount != nil {
		acc := secure.TeraboxAccount
		connected := len(acc.Cookies) > 0 || acc.VerifiedAt != nil
		return &ProviderAccountState{Connected: connected, VerifiedAt: acc.VerifiedAt}
	}
	return nil
}

// Additional types needed for descriptor enrichment — mirrors Rust provider_descriptor
type ProviderAccountState struct {
	Connected  bool    `json:"connected"`
	VerifiedAt *string `json:"verifiedAt,omitempty"`
}

// descriptorByName (9 linhas) implementa descriptorByName (9 linhas) no pacote providers, conforme o contrato de handler.go.
func descriptorByName(name string) sites.ProviderDescriptor {
	descs := sites.AllProviderDescriptors()
	for _, d := range descs {
		if d.Name == name {
			return d
		}
	}
	// pCloud não está na lista do Rust (/providers), mas o /detect do Go o
	// reconhece e devolve o descritor correto; por isso ele é montado aqui.
	if name == "pCloud" {
		return sites.ProviderDescriptor{
			ID:           "pcloud",
			Name:         "pCloud",
			Color:        "#2563eb",
			Capabilities: sites.ProviderCapabilities{SupportsParallelParts: true},
		}
	}
	return sites.ProviderDescriptor{ID: "unknown", Name: "Unknown", Color: "#64748b"}
}

// ListProviders GET /providers
func ListProviders(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	secure, _ := db.LoadSecureSettings(database)
	descs := sites.AllProviderDescriptors()
	// O /providers do Rust devolve id, name, color, capabilities e
	// accountState (quando existe); não tem o campo icon, que só o /detect usa.
	type enriched struct {
		ID           string                     `json:"id"`
		Name         string                     `json:"name"`
		Color        string                     `json:"color"`
		Capabilities sites.ProviderCapabilities `json:"capabilities"`
		AccountState *ProviderAccountState      `json:"accountState,omitempty"`
	}
	var out []enriched
	for _, d := range descs {
		// Normalize ID using providerIDFromName
		id := sites.ProviderID(d.Name)
		acc := accountStateForProvider(d.Name, secure)
		out = append(out, enriched{
			ID: id, Name: d.Name, Color: d.Color, Capabilities: d.Capabilities, AccountState: acc,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// DetectProvider GET /detect?url=...
func DetectProvider(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	rawURL := r.URL.Query().Get("url")
	if strings.TrimSpace(rawURL) == "" {
		writeError(w, http.StatusBadRequest, "url obrigatório")
		return
	}
	name := sites.DetectProviderName(rawURL)
	if name == "" {
		writeError(w, http.StatusBadRequest, "URL não reconhecida por nenhum provider suportado")
		return
	}
	secure, _ := db.LoadSecureSettings(database)
	desc := descriptorByName(name)
	// Enrich account state
	acc := accountStateForProvider(desc.Name, secure)
	// Ensure ID uses providerIDFromName mapping
	id := sites.ProviderID(desc.Name)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":           id,
		"name":         desc.Name,
		"icon":         id,
		"color":        desc.Color,
		"capabilities": desc.Capabilities,
		"accountState": acc,
	})
}

// FileInfo GET /file-info?url=...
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
	// Try to load cached channel thumbnail to pass as context (as Rust does)
	var cachedThumb *string
	if cached, err := db.LoadCachedFileInfo(database, rawURL); err == nil && cached != nil {
		cachedThumb = cached.ChannelThumbnailURL
	}

	client := fileInfoClient(database)

	// Attempt provider-specific fetch where available, otherwise generic HEAD
	var info models.FileInfo
	var err error
	switch name {
	case "YouTube":
		info, err = fetchYouTubeInfo(rawURL, database, cachedThumb)
	case "Gofile":
		info, err = fetchGofileInfo(rawURL, client)
	case "PixelDrain":
		info, err = fetchPixelDrainInfo(rawURL, client)
	case "MediaFire":
		info, err = fetchMediaFireInfo(rawURL, client)
	case "Google Drive":
		info, err = fetchGDriveInfo(rawURL, client)
	case "OneDrive":
		info, err = sites.SharePointProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "pCloud":
		info, err = sites.PCloudFileInfo(r.Context(), rawURL)
	case "Mega":
		info, err = sites.MegaProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "Terabox":
		info, err = sites.TeraboxProvider{}.FileInfo(r.Context(), rawURL)
	case "AkiraBox":
		info, err = sites.AkiraboxProvider{}.FileInfo(r.Context(), rawURL)
	case "Katfile":
		info, err = sites.KatfileProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "Send.now":
		info, err = sites.SendNowProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "1Fichier":
		info, err = sites.FichierProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "Rapidgator":
		info, err = sites.RapidgatorProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "Transfer.it":
		info, err = sites.TransferItProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "BRFiles":
		info, err = sites.BrfilesProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "BRUpload":
		info, err = sites.BruploadProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "MoonDL":
		info, err = sites.MoonDLProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "Drime":
		info, err = sites.DrimeProvider{}.FileInfo(r.Context(), client, rawURL, "")
	case "Internet Archive":
		info, err = sites.ArchiveProvider{}.FileInfo(r.Context(), client, rawURL, "")
	default:
		info, err = fetchDirectHTTPInfo(rawURL, client)
	}
	if err != nil {
		// Prettify similar to Rust downloads::prettify_download_error
		msg := err.Error()
		// Keep as is; Rust would map REMOVED etc but we keep simple
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// Save to cache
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

// CachedFileInfo GET /file-info/cache?url=...
func CachedFileInfo(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	rawURL := r.URL.Query().Get("url")
	if strings.TrimSpace(rawURL) == "" {
		writeError(w, http.StatusBadRequest, "url obrigatório")
		return
	}
	cached, err := db.LoadCachedFileInfo(database, rawURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Falha ao consultar o cache local: "+err.Error())
		return
	}
	if cached == nil {
		writeError(w, http.StatusNotFound, "Nenhum cache local encontrado para este link")
		return
	}
	// Map to Rust CachedFileInfo shape which is same as models.CachedFileInfo but with camelCase JSON from db.rs? Our model already has json tags fix.
	// Return same as Rust: direct struct
	writeJSON(w, http.StatusOK, cached)
}

// FileInfoCacheStats GET /file-info/cache/stats
func FileInfoCacheStats(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	entries, bytes, err := db.FileInfoCacheStats(database)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Falha ao medir o cache local: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"entries": entries, "bytes": bytes})
}

// ClearFileInfoCache DELETE /file-info/cache
func ClearFileInfoCache(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	removed, err := db.ClearFileInfoCache(database)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Falha ao limpar o cache local: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"removed": removed})
}

// --- FileInfo fetch helpers ---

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

// fetchDirectHTTPInfo (70 linhas) implementa fetchDirectHTTPInfo (70 linhas) no pacote providers, conforme o contrato de handler.go.
func fetchDirectHTTPInfo(rawURL string, client *http.Client) (models.FileInfo, error) {
	if client == nil {
		client = &http.Client{}
	}
	// Try HEAD first
	req, err := http.NewRequest("HEAD", rawURL, nil)
	if err != nil {
		return models.FileInfo{}, err
	}
	req.Header.Set("User-Agent", sites.DefaultUserAgent)
	resp, err := client.Do(req)
	if err != nil || (resp != nil && resp.StatusCode >= 400 && resp.StatusCode != http.StatusPartialContent) {
		if resp != nil {
			_ = resp.Body.Close()
		}
		// fallback to GET with range 0-0
		req2, _ := http.NewRequest("GET", rawURL, nil)
		req2.Header.Set("User-Agent", sites.DefaultUserAgent)
		req2.Header.Set("Range", "bytes=0-0")
		resp2, err2 := client.Do(req2)
		if err2 != nil {
			return models.FileInfo{}, err2
		}
		resp = resp2
		if resp.StatusCode >= 400 && resp.StatusCode != http.StatusPartialContent {
			// Try plain GET without range as last resort (some servers ignore Range)
			_ = resp.Body.Close()
			req3, _ := http.NewRequest("GET", rawURL, nil)
			req3.Header.Set("User-Agent", sites.DefaultUserAgent)
			resp3, err3 := client.Do(req3)
			if err3 != nil {
				return models.FileInfo{}, err3
			}
			resp = resp3
		}
	}
	if resp == nil {
		return models.FileInfo{}, fmt.Errorf("sem resposta")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusPartialContent {
		return models.FileInfo{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	size := uint64(0)
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		fmt.Sscanf(cl, "%d", &size)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		// parse "bytes 0-0/12345"
		parts := strings.Split(cr, "/")
		if len(parts) == 2 {
			fmt.Sscanf(parts[1], "%d", &size)
		}
	}
	// Filename from Content-Disposition or URL
	filename := handlerFilenameFromContentDisposition(resp.Header.Get("Content-Disposition"))
	if filename == "" {
		filename = handlerFilenameFromURL(rawURL)
	}
	// Fallback if disposition filename contains path
	filename = sites.SanitizeFilename(filename, "arquivo")
	var mime *string
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		mime = &ct
	}
	return models.FileInfo{
		Filename: filename,
		Size:     size,
		MimeType: mime,
		IsFolder: false,
	}, nil
}

// handlerFilenameFromContentDisposition (30 linhas) implementa handlerFilenameFromContentDisposition (30 linhas) no pacote providers, conforme o contrato de handler.go.
func handlerFilenameFromContentDisposition(v string) string {
	for _, part := range strings.Split(v, ";") {
		part = strings.TrimSpace(part)
		lower := strings.ToLower(part)
		if strings.HasPrefix(lower, "filename=") {
			if idx := strings.Index(part, "="); idx >= 0 {
				raw := strings.Trim(strings.TrimSpace(part[idx+1:]), "\"")
				if raw != "" {
					if decoded, err := url.QueryUnescape(raw); err == nil {
						raw = decoded
					}
					return raw
				}
			}
		}
		if strings.HasPrefix(lower, "filename*=") {
			if idx := strings.Index(part, "="); idx >= 0 {
				raw := strings.Trim(strings.TrimSpace(part[idx+1:]), "\"")
				if strings.HasPrefix(raw, "UTF-8''") {
					raw = raw[7:]
				}
				if decoded, err := url.QueryUnescape(raw); err == nil {
					return decoded
				}
				return raw
			}
		}
	}
	return ""
}

// handlerFilenameFromURL (23 linhas) implementa handlerFilenameFromURL (23 linhas) no pacote providers, conforme o contrato de handler.go.
func handlerFilenameFromURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "arquivo"
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	var last string
	for _, s := range segments {
		if s != "" {
			last = s
		}
	}
	if last == "" {
		return "arquivo"
	}
	if decoded, err := url.QueryUnescape(last); err == nil {
		last = decoded
	}
	if strings.TrimSpace(last) == "" {
		return "arquivo"
	}
	return last
}

// fetchGofileInfo pede nome, tamanho e filhos à API do Gofile. apiBase vazio
// usa o site real, ou GDL_GOFILE_API quando o teste aponta um servidor local.
func fetchGofileInfo(rawURL string, client *http.Client) (models.FileInfo, error) {
	return sites.GofileProvider{}.FileInfo(context.Background(), client, rawURL, "")
}

// fetchPixelDrainInfo pede à API o arquivo (/u) ou a lista (/l). Caminho que
// o host aceita mas não é /u/id nem /l/id devolve o erro do Rust, para o
// Capturador não tratar a página HTML como se fosse um arquivo.
func fetchPixelDrainInfo(rawURL string, client *http.Client) (models.FileInfo, error) {
	return sites.PixelDrainProvider{}.FileInfo(context.Background(), client, rawURL, "")
}

func fetchMediaFireInfo(rawURL string, client *http.Client) (models.FileInfo, error) {
	return sites.MediaFireProvider{}.FileInfo(context.Background(), client, rawURL, "")
}

// fetchGDriveInfo pede o arquivo ou a pasta ao Drive. GDL_GDRIVE_API, quando
// o e2e aponta um servidor local, entra dentro do provider.
func fetchGDriveInfo(rawURL string, client *http.Client) (models.FileInfo, error) {
	return sites.GDriveProvider{}.FileInfo(context.Background(), client, rawURL, "")
}

// fetchYouTubeInfo (29 linhas) implementa fetchYouTubeInfo (29 linhas) no pacote providers, conforme o contrato de handler.go.
func fetchYouTubeInfo(rawURL string, database *sql.DB, cachedThumb *string) (models.FileInfo, error) {
	ctx := sites.DefaultDownloadContext()
	if database != nil {
		if settings, err := db.LoadPublicSettings(database); err == nil {
			ctx = sites.DownloadContextFromSettings(settings)
		}
	}
	ctx.CachedChannelThumbnailURL = cachedThumb
	return sites.YouTubeProvider{}.InfoFor(rawURL, &ctx)
}

var _ = fmt.Sprintf
