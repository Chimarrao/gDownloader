package providers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gdownloader-go/internal/models"
)

// Portado de backend/src/providers/mediafire.rs

// MediaFireProvider é o tipo de dados de providers usado por mediafire.go.
type MediaFireProvider struct{}

// Matches diz se a URL pertence a este provider, validando host e formato do caminho.
func (p MediaFireProvider) Matches(rawURL string) bool {
	return HostMatches(rawURL, []string{"mediafire.com", "www.mediafire.com"})
}

// IsFolderURL informa se a condição descrita no nome é verdadeira.
func (p MediaFireProvider) IsFolderURL(rawURL string) bool {
	return strings.Contains(rawURL, "/folder/")
}

// ExtractFolderKey extrai folder key do conteúdo do site.
func (p MediaFireProvider) ExtractFolderKey(rawURL string) *string {
	pos := strings.Index(rawURL, "/folder/")
	if pos < 0 {
		return nil
	}
	after := rawURL[pos+8:]
	parts := strings.Split(after, "/")
	if len(parts) == 0 {
		return nil
	}
	key := strings.Split(parts[0], "?")[0]
	key = strings.Split(key, "#")[0]
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	return &key
}

// ExtractSelectedSubfolderKey extrai selected subfolder key do conteúdo do site.
func (p MediaFireProvider) ExtractSelectedSubfolderKey(rawURL string) *string {
	parts := strings.Split(rawURL, "#")
	if len(parts) < 2 {
		return nil
	}
	fragment := strings.TrimSpace(parts[1])
	if fragment == "" {
		return nil
	}
	return &fragment
}

// ExtractFilenameFromURL extrai filename from u r l do conteúdo do site.
func (p MediaFireProvider) ExtractFilenameFromURL(rawURL string) *string {
	pos := strings.Index(rawURL, "/file/")
	if pos < 0 {
		return nil
	}
	after := rawURL[pos+6:]
	segments := strings.Split(after, "/")
	var filtered []string
	for _, s := range segments {
		if s != "" {
			filtered = append(filtered, s)
		}
	}
	if len(filtered) < 2 {
		return nil
	}
	filename := strings.TrimSpace(filtered[1])
	if filename == "" {
		return nil
	}
	return &filename
}

var downloadButtonRe = regexp.MustCompile(`id="downloadButton"[^>]*href="([^"]+)"`)
var anchorRe = regexp.MustCompile(`<a[^>]+href="([^"]+)"`)

// ExtractDirectLink encontra o link direto de download no HTML.
func (p MediaFireProvider) ExtractDirectLink(html string) *string {
	if m := downloadButtonRe.FindStringSubmatch(html); len(m) > 1 {
		if strings.HasPrefix(m[1], "http") {
			return &m[1]
		}
	}
	matches := anchorRe.FindAllStringSubmatch(html, -1)
	for _, m := range matches {
		href := m[1]
		if !strings.HasPrefix(href, "http") {
			continue
		}
		u := ParseURL(href)
		if u == nil {
			continue
		}
		host := u.Hostname()
		isMF := host == "mediafire.com" || strings.HasSuffix(host, ".mediafire.com")
		if isMF && (strings.Contains(href, "/get/") || strings.Contains(href, "/download/")) {
			return &href
		}
	}
	return nil
}

// ResolveDirectDownloadURL resolve direct download u r l até o endereço final.
func (p MediaFireProvider) ResolveDirectDownloadURL(client *http.Client, pageURL string) (string, error) {
	resp, err := client.Get(pageURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	buf := make([]byte, 2*1024*1024)
	n, _ := resp.Body.Read(buf)
	html := string(buf[:n])
	if link := p.ExtractDirectLink(html); link != nil {
		return *link, nil
	}
	return "", fmt.Errorf("Link de download não encontrado na página do MediaFire")
}

// FetchFolderInfo busca folder info no servidor remoto.
func (p MediaFireProvider) FetchFolderInfo(client *http.Client, folderKey string) (map[string]interface{}, error) {
	u := fmt.Sprintf("https://www.mediafire.com/api/1.4/folder/get_info.php?folder_key=%s&response_format=json", folderKey)
	resp, err := client.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var data map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}

// FetchFolderFiles busca folder files no servidor remoto.
func (p MediaFireProvider) FetchFolderFiles(client *http.Client, folderKey string) ([]map[string]interface{}, error) {
	var files []map[string]interface{}
	chunk := 1
	for {
		u := fmt.Sprintf("https://www.mediafire.com/api/1.4/folder/get_content.php?folder_key=%s&content_type=files&response_format=json&chunk=%d", folderKey, chunk)
		resp, err := client.Get(u)
		if err != nil {
			return nil, err
		}
		var data map[string]interface{}
		if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
			resp.Body.Close()
			return nil, err
		}
		resp.Body.Close()
		respMap, _ := data["response"].(map[string]interface{})
		folderContent, _ := respMap["folder_content"].(map[string]interface{})
		if arr, ok := folderContent["files"].([]interface{}); ok {
			for _, f := range arr {
				if m, ok := f.(map[string]interface{}); ok {
					files = append(files, m)
				}
			}
		}
		more, _ := folderContent["more_chunks"].(string)
		if more != "yes" {
			break
		}
		chunk++
	}
	return files, nil
}

// ResolveEffectiveFolderKey resolve effective folder key até o endereço final.
func (p MediaFireProvider) ResolveEffectiveFolderKey(client *http.Client, rawURL string) (string, error) {
	rootKey := p.ExtractFolderKey(rawURL)
	if rootKey == nil {
		return "", fmt.Errorf("URL de pasta do MediaFire inválida: %s", rawURL)
	}
	selectedKey := p.ExtractSelectedSubfolderKey(rawURL)
	if selectedKey == nil {
		return *rootKey, nil
	}
	// Verify if selectedKey is direct child of root
	u := fmt.Sprintf("https://www.mediafire.com/api/1.4/folder/get_content.php?folder_key=%s&content_type=folders&response_format=json", *rootKey)
	resp, err := client.Get(u)
	if err != nil {
		return *rootKey, nil
	}
	defer resp.Body.Close()
	var data map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return *rootKey, nil
	}
	respMap, _ := data["response"].(map[string]interface{})
	folderContent, _ := respMap["folder_content"].(map[string]interface{})
	if folders, ok := folderContent["folders"].([]interface{}); ok {
		for _, f := range folders {
			if m, ok := f.(map[string]interface{}); ok {
				if fk, ok := m["folderkey"].(string); ok && fk == *selectedKey {
					return *selectedKey, nil
				}
			}
		}
	}
	return *rootKey, nil
}

// FetchFolderSubfolders busca folder subfolders no servidor remoto.
func (p MediaFireProvider) FetchFolderSubfolders(client *http.Client, folderKey string) ([]map[string]interface{}, error) {
	var folders []map[string]interface{}
	chunk := 1
	for {
		u := fmt.Sprintf("https://www.mediafire.com/api/1.4/folder/get_content.php?folder_key=%s&content_type=folders&response_format=json&chunk=%d", folderKey, chunk)
		resp, err := client.Get(u)
		if err != nil {
			return nil, fmt.Errorf("listar subpastas do MediaFire: %w", err)
		}
		var data map[string]interface{}
		err = json.NewDecoder(resp.Body).Decode(&data)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("ler subpastas do MediaFire: %w", err)
		}
		respMap, _ := data["response"].(map[string]interface{})
		folderContent, _ := respMap["folder_content"].(map[string]interface{})
		if arr, ok := folderContent["folders"].([]interface{}); ok {
			for _, folder := range arr {
				if item, ok := folder.(map[string]interface{}); ok {
					folders = append(folders, item)
				}
			}
		}
		more, _ := folderContent["more_chunks"].(string)
		if more != "yes" {
			break
		}
		chunk++
	}
	return folders, nil
}

func mediafireFileSize(file map[string]interface{}) uint64 {
	raw, _ := file["size"].(string)
	n, _ := strconv.ParseUint(raw, 10, 64)
	return n
}

type mediafireEntry struct {
	filename  string
	path      string
	size      uint64
	mime      string
	sourceURL string
}

// collectFolderEntries (50 linhas) implementa collectFolderEntries (50 linhas) no pacote providers, conforme o contrato de mediafire.go.
func (p MediaFireProvider) collectFolderEntries(client *http.Client, folderKey, prefix string) ([]mediafireEntry, error) {
	type pendingFolder struct {
		key    string
		prefix string
	}
	pending := []pendingFolder{{key: folderKey, prefix: prefix}}
	var out []mediafireEntry
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		files, err := p.FetchFolderFiles(client, current.key)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			name, _ := file["filename"].(string)
			filename := SanitizeFilename(name, "arquivo_mediafire")
			path := filename
			if current.prefix != "" {
				path = current.prefix + "/" + filename
			}
			source := ""
			if links, ok := file["links"].(map[string]interface{}); ok {
				source, _ = links["normal_download"].(string)
			}
			mime, _ := file["mimetype"].(string)
			out = append(out, mediafireEntry{
				filename: filename, path: path, size: mediafireFileSize(file), mime: mime, sourceURL: source,
			})
		}
		folders, err := p.FetchFolderSubfolders(client, current.key)
		if err != nil {
			return nil, err
		}
		for _, folder := range folders {
			childKey, _ := folder["folderkey"].(string)
			if childKey == "" {
				return nil, fmt.Errorf("subpasta do MediaFire sem folderkey")
			}
			folderNameRaw, _ := folder["name"].(string)
			folderName := SanitizeFilename(folderNameRaw, "pasta_mediafire")
			nextPrefix := folderName
			if current.prefix != "" {
				nextPrefix = current.prefix + "/" + folderName
			}
			pending = append(pending, pendingFolder{key: childKey, prefix: nextPrefix})
		}
	}
	return out, nil
}

// FileInfo descreve o arquivo ou a pasta. Pasta soma os filhos (incluindo
// subpastas). Arquivo solto resolve o botão de download e lê o tamanho no HEAD.
func (p MediaFireProvider) FileInfo(rawURL string) (models.FileInfo, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	if p.IsFolderURL(rawURL) {
		folderKey, err := p.ResolveEffectiveFolderKey(client, rawURL)
		if err != nil {
			return models.FileInfo{}, err
		}
		info, err := p.FetchFolderInfo(client, folderKey)
		if err != nil {
			return models.FileInfo{}, fmt.Errorf("info da pasta MediaFire: %w", err)
		}
		folderName := "pasta_mediafire"
		if response, ok := info["response"].(map[string]interface{}); ok {
			if folderInfo, ok := response["folder_info"].(map[string]interface{}); ok {
				if name, ok := folderInfo["name"].(string); ok && name != "" {
					folderName = name
				}
			}
		}
		entries, err := p.collectFolderEntries(client, folderKey, "")
		if err != nil {
			return models.FileInfo{}, err
		}
		children := make([]models.FileChildInfo, 0, len(entries))
		var total uint64
		for _, entry := range entries {
			child := models.FileChildInfo{Filename: entry.filename, Size: entry.size, IsFolder: false}
			if entry.path != "" {
				path := entry.path
				child.Path = &path
			}
			if entry.sourceURL != "" {
				source := entry.sourceURL
				child.SourceURL = &source
			}
			if entry.mime != "" {
				mime := entry.mime
				child.MimeType = &mime
			}
			total += entry.size
			children = append(children, child)
		}
		var childPtr *[]models.FileChildInfo
		if len(children) > 0 {
			childPtr = &children
		}
		return models.FileInfo{
			Filename: SanitizeFilename(folderName, "pasta_mediafire"),
			Size:     total,
			IsFolder: true,
			Children: childPtr,
		}, nil
	}

	directURL, err := p.ResolveDirectDownloadURL(client, rawURL)
	if err != nil {
		return models.FileInfo{}, err
	}
	size, mime := probeMediaFireSize(client, directURL)
	filename := "arquivo_mediafire"
	if name := p.ExtractFilenameFromURL(rawURL); name != nil {
		filename = *name
	}
	var mimePtr *string
	if mime != "" {
		mimePtr = &mime
	}
	return models.FileInfo{Filename: filename, Size: size, MimeType: mimePtr, IsFolder: false}, nil
}

// probeMediaFireSize (33 linhas) implementa probeMediaFireSize (33 linhas) no pacote providers, conforme o contrato de mediafire.go.
func probeMediaFireSize(client *http.Client, directURL string) (uint64, string) {
	req, err := http.NewRequest(http.MethodHead, directURL, nil)
	if err != nil {
		return 0, ""
	}
	resp, err := client.Do(req)
	if err != nil {
		req, err = http.NewRequest(http.MethodGet, directURL, nil)
		if err != nil {
			return 0, ""
		}
		req.Header.Set("Range", "bytes=0-0")
		resp, err = client.Do(req)
		if err != nil {
			return 0, ""
		}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1))
	var size uint64
	if resp.ContentLength > 0 {
		size = uint64(resp.ContentLength)
	}
	if size == 0 {
		if contentRange := resp.Header.Get("Content-Range"); contentRange != "" {
			parts := strings.Split(contentRange, "/")
			if n, err := strconv.ParseUint(parts[len(parts)-1], 10, 64); err == nil {
				size = n
			}
		}
	}
	return size, resp.Header.Get("Content-Type")
}
