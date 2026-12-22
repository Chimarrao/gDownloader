package sites

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"gdownloader-go/internal/models"
)

type mediafireEntry struct {
	filename  string
	path      string
	size      uint64
	mime      string
	sourceURL string
}

type mediaFirePending struct {
	key    string
	prefix string
}

// ListFolder monta a árvore a partir da API. Não abre a página de cada arquivo:
// o href do botão expira, então a resolução fica para o momento do Fetch.
func (p MediaFireProvider) ListFolder(ctx context.Context, client *http.Client, rawURL, apiBase string) (MediaFireFolder, error) {
	client = mediaFireClient(client)
	origin := mediaFireOrigin(apiBase)
	key, err := p.resolveEffectiveFolderKey(ctx, client, rawURL, origin)
	if err != nil {
		return MediaFireFolder{}, err
	}
	info, err := p.fetchFolderInfo(ctx, client, origin, key)
	if err != nil {
		return MediaFireFolder{}, fmt.Errorf("info da pasta MediaFire: %w", err)
	}
	entries, err := p.collectFolderEntries(ctx, client, origin, key, "")
	if err != nil {
		return MediaFireFolder{}, err
	}
	folder := MediaFireFolder{Title: mediaFireFolderTitle(info)}
	for _, entry := range entries {
		folder.Files = append(folder.Files, MediaFireFile{
			Name: entry.filename, Path: entry.path, Size: entry.size, Mime: entry.mime, PageURL: entry.sourceURL,
		})
	}
	return folder, nil
}

// FileInfo descreve o arquivo ou a pasta. apiBase vazio usa o site real, ou
// GDL_MEDIAFIRE_API quando o e2e aponta um servidor local.
func (p MediaFireProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	client = mediaFireClient(client)
	if p.IsFolderURL(rawURL) {
		return p.folderFileInfo(ctx, client, rawURL, apiBase)
	}
	return p.singleFileInfo(ctx, client, rawURL, apiBase)
}

// folderFileInfo soma os filhos, inclusive os da subpasta. O nome da pasta
// passa pelo mesmo saneamento do disco; o sourceUrl do filho continua a página.
func (p MediaFireProvider) folderFileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	folder, err := p.ListFolder(ctx, client, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	children := make([]models.FileChildInfo, 0, len(folder.Files))
	var total uint64
	for _, file := range folder.Files {
		child := models.FileChildInfo{Filename: file.Name, Size: file.Size, IsFolder: false}
		if file.Path != "" {
			path := file.Path
			child.Path = &path
		}
		if file.PageURL != "" {
			source := file.PageURL
			child.SourceURL = &source
		}
		if file.Mime != "" {
			mime := file.Mime
			child.MimeType = &mime
		}
		total += file.Size
		children = append(children, child)
	}
	return models.FileInfo{Filename: folder.Title, Size: total, IsFolder: true, Children: &children}, nil
}

// singleFileInfo abre a página, acha o botão e mede o arquivo. O nome fica
// cru, como o file-info do Rust; zero bytes não vira erro.
func (p MediaFireProvider) singleFileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	page, err := mediaFirePage(rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	directURL, err := p.ResolveDirectDownloadURL(ctx, client, page)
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

// mediaFireFolderTitle usa o nome da API quando a chave existe e não é vazia.
// Sem isso, a pasta no disco se chama pasta_mediafire, que é o fallback do Rust.
func mediaFireFolderTitle(info map[string]interface{}) string {
	name := "pasta_mediafire"
	response, _ := info["response"].(map[string]interface{})
	folderInfo, _ := response["folder_info"].(map[string]interface{})
	if raw, ok := folderInfo["name"].(string); ok && strings.TrimSpace(raw) != "" {
		name = raw
	}
	return SanitizeFilename(name, "pasta_mediafire")
}

// collectFolderEntries desce a árvore em pilha, como o Rust. O caminho relativo
// junta o nome sanitizado da subpasta; arquivo sem links fica com source vazio.
func (p MediaFireProvider) collectFolderEntries(ctx context.Context, client *http.Client, origin, folderKey, prefix string) ([]mediafireEntry, error) {
	pending := []mediaFirePending{{key: folderKey, prefix: prefix}}
	var out []mediafireEntry
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		files, err := p.fetchFolderFiles(ctx, client, origin, current.key)
		if err != nil {
			return nil, err
		}
		out = append(out, mediaFireEntries(files, current.prefix)...)
		folders, err := p.fetchFolderSubfolders(ctx, client, origin, current.key)
		if err != nil {
			return nil, err
		}
		children, err := mediaFireChildFolders(folders, current.prefix)
		if err != nil {
			return nil, err
		}
		pending = append(pending, children...)
	}
	return out, nil
}

// mediaFireEntries transforma o JSON de files no que a lista mostra. O nome
// no disco troca barra por underscore; o source é links.normal_download.
func mediaFireEntries(files []map[string]interface{}, prefix string) []mediafireEntry {
	out := make([]mediafireEntry, 0, len(files))
	for _, file := range files {
		raw, _ := file["filename"].(string)
		filename := SanitizeFilename(raw, "arquivo_mediafire")
		path := filename
		if prefix != "" {
			path = prefix + "/" + filename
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
	return out
}

// mediaFireChildFolders empilha as subpastas. Sem folderkey a árvore está
// incompleta e o erro é o mesmo texto que o coletor do Rust devolve.
func mediaFireChildFolders(folders []map[string]interface{}, prefix string) ([]mediaFirePending, error) {
	out := make([]mediaFirePending, 0, len(folders))
	for _, folder := range folders {
		childKey, _ := folder["folderkey"].(string)
		if childKey == "" {
			return nil, fmt.Errorf("subpasta do MediaFire sem folderkey")
		}
		raw, _ := folder["name"].(string)
		name := SanitizeFilename(raw, "pasta_mediafire")
		next := name
		if prefix != "" {
			next = prefix + "/" + name
		}
		out = append(out, mediaFirePending{key: childKey, prefix: next})
	}
	return out, nil
}

// probeMediaFireSize tenta HEAD e, se a rede falhar, um GET com Range de um
// byte. Content-Length zero cai no total do Content-Range. MIME pode vir vazio.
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
	size := uint64(0)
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
