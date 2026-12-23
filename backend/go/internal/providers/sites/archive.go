package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"gdownloader-go/internal/models"
)

// ArchiveProvider baixa do Internet Archive (archive.org). O link /download/<item> é o item
// inteiro (uma pasta com os arquivos originais) e /download/<item>/<arquivo> é um arquivo só. A
// lista de arquivos vem da API de metadados; os bytes, do próprio /download.
type ArchiveProvider struct{}

// archiveDefaultBase é o site real; GDL_ARCHIVE_API aponta o e2e para um servidor local.
const archiveDefaultBase = "https://archive.org"

var archiveHosts = []string{"archive.org", "www.archive.org"}

// ArchiveTarget é o que se lê do link: o item e, quando o link é de um arquivo, o nome dele.
type ArchiveTarget struct {
	Identifier string
	// Filename vazio quer dizer "o item inteiro".
	Filename string
}

// ArchiveFile é um arquivo do item, com o endereço pronto para baixar.
type ArchiveFile struct {
	Filename  string
	Size      uint64
	MimeType  *string
	SourceURL string
}

// Matches aceita só os links /download/... do archive.org; a busca e a home não são downloads.
func (p ArchiveProvider) Matches(rawURL string) bool {
	return p.ParseTarget(rawURL) != nil
}

// ParseTarget lê /download/<item> ou /download/<item>/<arquivo> (o nome vem decodificado).
// Devolve nil para qualquer outro caminho.
func (p ArchiveProvider) ParseTarget(rawURL string) *ArchiveTarget {
	if !HostMatches(rawURL, archiveHosts) {
		return nil
	}
	segments := PathSegments(rawURL)
	if len(segments) < 2 || segments[0] != "download" || segments[1] == "" {
		return nil
	}
	target := &ArchiveTarget{Identifier: segments[1]}
	if len(segments) >= 3 && segments[2] != "" {
		target.Filename = segments[2]
		if decoded, err := url.PathUnescape(segments[2]); err == nil && decoded != "" {
			target.Filename = decoded
		}
	}
	return target
}

// SingleFileURL é o endereço dos bytes de um link de arquivo (/download/<item>/<arquivo>): o
// mesmo link com o servidor trocado quando há override do teste, e escapado como o site espera.
func (p ArchiveProvider) SingleFileURL(rawURL, apiBase string) string {
	target := p.ParseTarget(rawURL)
	return archiveFileURL(baseURL(apiBase, "GDL_ARCHIVE_API", archiveDefaultBase), target.Identifier, target.Filename)
}

// archiveFileURL é o endereço de download de um arquivo do item.
func archiveFileURL(base, identifier, filename string) string {
	return fmt.Sprintf("%s/download/%s/%s", base, url.PathEscape(identifier), url.PathEscape(filename))
}

// Files lista os arquivos do item pela API de metadados. apiBase vazio usa o site real (ou o
// GDL_ARCHIVE_API do e2e). Quando o item tem arquivos originais, só eles entram: os derivados
// que o Archive gera continuam acessíveis pelo link direto, sem poluir a lista.
func (p ArchiveProvider) Files(ctx context.Context, client *http.Client, identifier, apiBase string) ([]ArchiveFile, error) {
	base := baseURL(apiBase, "GDL_ARCHIVE_API", archiveDefaultBase)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/metadata/"+url.PathEscape(identifier), nil)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		return nil, fmt.Errorf("Internet Archive HTTP %d", response.StatusCode)
	}
	body, _ := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	var metadata struct {
		Files []map[string]any `json:"files"`
	}
	if err := json.Unmarshal(body, &metadata); err != nil || metadata.Files == nil {
		return nil, fmt.Errorf("Internet Archive não retornou arquivos para este item")
	}
	return archiveFiles(metadata.Files, identifier, base), nil
}

// archiveFiles converte a lista da API: tira pastas, arquivos internos do Archive (__ia_*,
// _meta.xml, _meta.sqlite) e os de tamanho zero; se há originais, tira os derivados.
func archiveFiles(raw []map[string]any, identifier, base string) []ArchiveFile {
	hasOriginal := false
	for _, entry := range raw {
		if source, _ := entry["source"].(string); source == "original" {
			hasOriginal = true
		}
	}
	var files []ArchiveFile
	for _, entry := range raw {
		name, _ := entry["name"].(string)
		name = strings.TrimSpace(name)
		if archiveInternalName(name, identifier) {
			continue
		}
		size := archiveEntrySize(entry["size"])
		source, _ := entry["source"].(string)
		if size == 0 || (hasOriginal && source != "original") {
			continue
		}
		file := ArchiveFile{Filename: safeDiskName(name, "arquivo_archive"), Size: size, SourceURL: archiveFileURL(base, identifier, name)}
		if format, _ := entry["format"].(string); format != "" {
			file.MimeType = &format
		}
		files = append(files, file)
	}
	return files
}

// archiveInternalName reconhece o que não é conteúdo do item: vazio, pasta, arquivos __ia_* e os
// de metadados.
func archiveInternalName(name, identifier string) bool {
	return name == "" || strings.HasSuffix(name, "/") || strings.HasPrefix(name, "__ia_") ||
		name == identifier+"_meta.xml" || name == identifier+"_meta.sqlite"
}

// archiveEntrySize lê o tamanho, que a API manda como número ou como texto; zero se faltar.
func archiveEntrySize(raw any) uint64 {
	switch value := raw.(type) {
	case float64:
		return uint64(value)
	case string:
		var size uint64
		_, _ = fmt.Sscanf(value, "%d", &size)
		return size
	}
	return 0
}

// FileInfo descreve o link para o Capturador: o arquivo, ou o item como pasta com um filho por
// arquivo (o link individual de cada um vai em SourceURL, para a seleção).
func (p ArchiveProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	target := p.ParseTarget(rawURL)
	if target == nil {
		return models.FileInfo{}, fmt.Errorf("URL do Internet Archive inválida")
	}
	files, err := p.Files(ctx, client, target.Identifier, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	if target.Filename != "" {
		for _, file := range files {
			if file.Filename == target.Filename {
				return models.FileInfo{Filename: file.Filename, Size: file.Size, MimeType: file.MimeType}, nil
			}
		}
		return models.FileInfo{}, fmt.Errorf("Arquivo não encontrado no item do Internet Archive")
	}
	if len(files) == 0 {
		return models.FileInfo{}, fmt.Errorf("Item do Internet Archive não contém arquivos originais disponíveis")
	}
	var total uint64
	children := make([]models.FileChildInfo, 0, len(files))
	for _, file := range files {
		source := file.SourceURL
		children = append(children, models.FileChildInfo{Filename: file.Filename, Size: file.Size, MimeType: file.MimeType, SourceURL: &source})
		total += file.Size
	}
	return models.FileInfo{Filename: safeDiskName(target.Identifier, "internet_archive"), Size: total, IsFolder: true, Children: &children}, nil
}
