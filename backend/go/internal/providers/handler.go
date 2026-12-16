package providers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/models"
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

// detectProviderName devolve o nome do provider que reconhece a URL, seguindo
// EXATAMENTE a ordem de detect_provider em backend/rust/src/providers/mod.rs.
// Cada provider valida host E formato do caminho (a mesma lógica de matches()
// do Rust); o primeiro que casar vence. Por último, qualquer URL http/https
// vira "Direct HTTP" (a regra que o Go precisa manter depois de tirar o Rust).
func detectProviderName(rawURL string) string {
	if megaMatches(rawURL) {
		return "Mega"
	}
	if (MediaFireProvider{}).Matches(rawURL) {
		return "MediaFire"
	}
	if (DrimeProvider{}).Matches(rawURL) {
		return "Drime"
	}
	if (FichierProvider{}).Matches(rawURL) {
		return "1Fichier"
	}
	if teraboxMatches(rawURL) {
		return "Terabox"
	}
	if (TransferItProvider{}).Matches(rawURL) {
		return "Transfer.it"
	}
	if (SendNowProvider{}).Matches(rawURL) {
		return "Send.now"
	}
	if (ArchiveProvider{}).Matches(rawURL) {
		return "Internet Archive"
	}
	if (YouTubeProvider{}).Matches(rawURL) {
		return "YouTube"
	}
	// O OneDrive de empresa vem antes do SharePoint genérico (como no Rust).
	if oneDriveBusinessMatches(rawURL) {
		return "OneDrive"
	}
	if (SharePointProvider{}).Matches(rawURL) {
		return "OneDrive"
	}
	if pCloudMatches(rawURL) {
		return "pCloud"
	}
	if (GDriveProvider{}).Matches(rawURL) {
		return "Google Drive"
	}
	if (GofileProvider{}).Matches(rawURL) {
		return "Gofile"
	}
	if (PixelDrainProvider{}).Matches(rawURL) {
		return "PixelDrain"
	}
	if (RapidgatorProvider{}).Matches(rawURL) {
		return "Rapidgator"
	}
	if (BruploadProvider{}).Matches(rawURL) {
		return "BRUpload"
	}
	if (BrfilesProvider{}).Matches(rawURL) {
		return "BRFiles"
	}
	if (MoonDLProvider{}).Matches(rawURL) {
		return "MoonDL"
	}
	if (AkiraboxProvider{}).Matches(rawURL) {
		return "AkiraBox"
	}
	if katfileMatches(rawURL) {
		return "Katfile"
	}
	if (DirectHTTPProvider{}).Matches(rawURL) {
		return "Direct HTTP"
	}
	return ""
}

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
func descriptorByName(name string) ProviderDescriptor {
	descs := AllProviderDescriptors()
	for _, d := range descs {
		if d.Name == name {
			return d
		}
	}
	return ProviderDescriptor{ID: "unknown", Name: "Unknown", Color: "#64748b"}
}

// ListProviders GET /providers
func ListProviders(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	secure, _ := db.LoadSecureSettings(database)
	descs := AllProviderDescriptors()
	type enriched struct {
		ID           string                `json:"id"`
		Name         string                `json:"name"`
		Icon         string                `json:"icon"`
		Color        string                `json:"color"`
		Capabilities ProviderCapabilities  `json:"capabilities"`
		AccountState *ProviderAccountState `json:"accountState,omitempty"`
	}
	var out []enriched
	for _, d := range descs {
		// Normalize ID using providerIDFromName
		id := providerIDFromName(d.Name)
		acc := accountStateForProvider(d.Name, secure)
		out = append(out, enriched{
			ID: id, Name: d.Name, Icon: id, Color: d.Color, Capabilities: d.Capabilities, AccountState: acc,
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
	name := detectProviderName(rawURL)
	if name == "" {
		writeError(w, http.StatusBadRequest, "URL não reconhecida por nenhum provider suportado")
		return
	}
	secure, _ := db.LoadSecureSettings(database)
	desc := descriptorByName(name)
	// Enrich account state
	acc := accountStateForProvider(desc.Name, secure)
	// Ensure ID uses providerIDFromName mapping
	id := providerIDFromName(desc.Name)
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
	name := detectProviderName(rawURL)
	if name == "" {
		writeError(w, http.StatusBadRequest, "URL não reconhecida")
		return
	}
	// Try to load cached channel thumbnail to pass as context (as Rust does)
	var cachedThumb *string
	if cached, err := db.LoadCachedFileInfo(database, rawURL); err == nil && cached != nil {
		cachedThumb = cached.ChannelThumbnailURL
	}

	// Attempt provider-specific fetch where available, otherwise generic HEAD
	var info models.FileInfo
	var err error
	switch name {
	case "YouTube":
		info, err = fetchYouTubeInfo(rawURL, database, cachedThumb)
	case "Gofile":
		info, err = fetchGofileInfo(rawURL)
	case "PixelDrain":
		info, err = fetchPixelDrainInfo(rawURL)
	case "MediaFire":
		info, err = fetchMediaFireInfo(rawURL)
	case "Google Drive":
		info, err = fetchGDriveInfo(rawURL)
	default:
		info, err = fetchDirectHTTPInfo(rawURL)
	}
	if err != nil {
		// Prettify similar to Rust downloads::prettify_download_error
		msg := err.Error()
		// Keep as is; Rust would map REMOVED etc but we keep simple
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// Save to cache
	providerID := providerIDFromName(name)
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

// fetchDirectHTTPInfo (70 linhas) implementa fetchDirectHTTPInfo (70 linhas) no pacote providers, conforme o contrato de handler.go.
func fetchDirectHTTPInfo(rawURL string) (models.FileInfo, error) {
	client := &http.Client{}
	// Try HEAD first
	req, err := http.NewRequest("HEAD", rawURL, nil)
	if err != nil {
		return models.FileInfo{}, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	resp, err := client.Do(req)
	if err != nil || (resp != nil && resp.StatusCode >= 400 && resp.StatusCode != http.StatusPartialContent) {
		if resp != nil {
			_ = resp.Body.Close()
		}
		// fallback to GET with range 0-0
		req2, _ := http.NewRequest("GET", rawURL, nil)
		req2.Header.Set("User-Agent", DefaultUserAgent)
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
			req3.Header.Set("User-Agent", DefaultUserAgent)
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
	filename = SanitizeFilename(filename, "arquivo")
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

// fetchGofileInfo (33 linhas) implementa fetchGofileInfo (33 linhas) no pacote providers, conforme o contrato de handler.go.
func fetchGofileInfo(rawURL string) (models.FileInfo, error) {
	// Use Go provider if available
	p := GofileProvider{}
	client := &http.Client{}
	name, size, isFolder, files, err := p.FileInfo(client, rawURL)
	if err != nil {
		return models.FileInfo{}, err
	}
	var children *[]models.FileChildInfo
	if isFolder {
		var list []models.FileChildInfo
		for _, f := range files {
			mime := ""
			if f.MimeType != nil {
				mime = *f.MimeType
			}
			var mimePtr *string
			if mime != "" {
				mimePtr = &mime
			}
			src := p.ChildSourceURL(*p.ContentID(rawURL), f.ID)
			list = append(list, models.FileChildInfo{
				Filename:  f.Name,
				Size:      f.Size,
				MimeType:  mimePtr,
				IsFolder:  false,
				SourceURL: &src,
			})
		}
		children = &list
	}
	return models.FileInfo{Filename: name, Size: size, IsFolder: isFolder, Children: children}, nil
}

// fetchPixelDrainInfo (69 linhas) implementa fetchPixelDrainInfo (69 linhas) no pacote providers, conforme o contrato de handler.go.
func fetchPixelDrainInfo(rawURL string) (models.FileInfo, error) {
	p := PixelDrainProvider{}
	target := p.ParseTarget(rawURL)
	if target == nil {
		return fetchDirectHTTPInfo(rawURL)
	}
	client := &http.Client{}
	if target.Type == PixelDrainFile {
		data, err := p.FetchFileInfo(client, target.ID)
		if err != nil {
			return models.FileInfo{}, err
		}
		name, _ := data["name"].(string)
		if name == "" {
			name, _ = data["title"].(string)
		}
		var size uint64
		switch v := data["size"].(type) {
		case float64:
			size = uint64(v)
		case int64:
			size = uint64(v)
		}
		return models.FileInfo{Filename: SanitizeFilename(name, "arquivo"), Size: size, IsFolder: false}, nil
	}
	// list
	data, err := p.FetchListInfo(client, target.ID)
	if err != nil {
		return models.FileInfo{}, err
	}
	// data contains files
	var total uint64
	var files []models.FileChildInfo
	if children, ok := data["files"].([]interface{}); ok {
		for _, it := range children {
			if m, ok := it.(map[string]interface{}); ok {
				name, _ := m["name"].(string)
				var sz uint64
				switch v := m["size"].(type) {
				case float64:
					sz = uint64(v)
				}
				total += sz
				child := models.FileChildInfo{Filename: name, Size: sz}
				// Sem SourceURL o front não consegue selecionar/baixar arquivos
				// individuais da pasta (ver LinkGrabber.vue selectableChildren,
				// que filtra por child.sourceUrl) — mesmo padrão do provider Rust
				// (pixeldrain.rs): https://pixeldrain.com/u/{id}.
				if id, ok := m["id"].(string); ok && id != "" {
					src := "https://pixeldrain.com/u/" + id
					child.SourceURL = &src
				}
				if mime, ok := m["mime_type"].(string); ok && mime != "" {
					child.MimeType = &mime
				}
				files = append(files, child)
			}
		}
	}
	title, _ := data["title"].(string)
	if title == "" {
		title = target.ID
	}
	var ch *[]models.FileChildInfo
	if len(files) > 0 {
		ch = &files
	}
	return models.FileInfo{Filename: SanitizeFilename(title, "arquivo"), Size: total, IsFolder: true, Children: ch}, nil
}

func fetchMediaFireInfo(rawURL string) (models.FileInfo, error) {
	return MediaFireProvider{}.FileInfo(rawURL)
}

// fetchGDriveInfo (30 linhas) implementa fetchGDriveInfo (30 linhas) no pacote providers, conforme o contrato de handler.go.
func fetchGDriveInfo(rawURL string) (models.FileInfo, error) {
	// Use GDrive provider parsing
	p := GDriveProvider{}
	if id := p.ExtractID(rawURL); id != nil {
		// Try HEAD on download URL
		dlURL := p.DownloadURL(*id)
		info, err := fetchDirectHTTPInfo(dlURL)
		if err == nil && info.Filename != "" && info.Filename != "arquivo" {
			return info, nil
		}
		// fallback to parsing title from HTML?
		client := &http.Client{}
		req, _ := http.NewRequest("GET", rawURL, nil)
		req.Header.Set("User-Agent", DefaultUserAgent)
		resp, err := client.Do(req)
		if err == nil {
			defer resp.Body.Close()
			// generic fallback
			if info.Filename == "arquivo" {
				info.Filename = handlerFilenameFromURL(rawURL)
			}
			return info, nil
		}
		return info, nil
	}
	if fid := p.ExtractFolderID(rawURL); fid != nil {
		return models.FileInfo{Filename: SanitizeFilename(*fid, "pasta"), IsFolder: true, Size: 0}, nil
	}
	return fetchDirectHTTPInfo(rawURL)
}

// fetchYouTubeInfo (29 linhas) implementa fetchYouTubeInfo (29 linhas) no pacote providers, conforme o contrato de handler.go.
func fetchYouTubeInfo(rawURL string, database *sql.DB, cachedThumb *string) (models.FileInfo, error) {
	p := YouTubeProvider{}
	// Build DownloadContext from PublicSettings like Rust does (DownloadContext::default + public settings)
	ctx := DefaultDownloadContext()
	ctx.CachedChannelThumbnailURL = cachedThumb
	if database != nil {
		if pub, err := db.LoadPublicSettings(database); err == nil {
			ctx.ProxyMode = pub.ProxyMode
			ctx.ProxyHost = pub.ProxyHost
			ctx.ProxyPort = pub.ProxyPort
			if pub.ProxyUsername != nil {
				ctx.ProxyUsername = pub.ProxyUsername
			}
			if pub.ProxyPassword != nil {
				ctx.ProxyPassword = pub.ProxyPassword
			}
			ctx.YoutubeUseCookies = pub.YoutubeUseCookies
			ctx.YoutubeCookieBrowser = pub.YoutubeCookieBrowser
			ctx.YoutubeCookiesFile = pub.YoutubeCookiesFile
			ctx.YoutubeMergeFormat = pub.YoutubeMergeFormat
			ctx.YoutubeDownloadSubs = pub.YoutubeDownloadSubs
			ctx.YoutubeSubLangs = pub.YoutubeSubLangs
			ctx.YoutubeEmbedSubs = pub.YoutubeEmbedSubs
			ctx.YoutubeSplitChapters = pub.YoutubeSplitChapters
			ctx.YoutubeDownloadPack = pub.YoutubeDownloadPack
		}
	}
	return p.InfoFor(rawURL, &ctx)
}

var _ = fmt.Sprintf

// DetectProviderName devolve o nome do provider de uma URL ("PixelDrain",
// "MediaFire"...) ou "" quando nenhum reconhece. É o mesmo nome gravado na
// coluna `provider` da tabela downloads.
func DetectProviderName(rawURL string) string {
	return detectProviderName(rawURL)
}
