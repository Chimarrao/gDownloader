package providers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Portado de backend/src/providers/archive.rs — Internet Archive.

const archiveHost = "archive.org"

var archiveHosts = []string{"archive.org", "www.archive.org"}

// ArchiveProvider implementa as regras do Internet Archive: reconhece links /download/<id>
// (item inteiro) e /download/<id>/<arquivo>, e busca a lista de arquivos na API de metadados.
type ArchiveProvider struct{}

// ArchiveTargetType diz se o link aponta para o item inteiro (ArchiveItem) ou para um arquivo
// dentro dele (ArchiveFileKind).
type ArchiveTargetType string

const (
	// ArchiveItem marca o link /download/<id>, que representa o item completo (pasta).
	ArchiveItem ArchiveTargetType = "item"
	// ArchiveFileKind marca o link /download/<id>/<arquivo>, que aponta para um arquivo só.
	ArchiveFileKind ArchiveTargetType = "file"
)

// ArchiveTarget é o alvo que ParseTarget extraiu da URL: tipo, identificador do item e, no
// caso de arquivo único, o nome já decodificado.
type ArchiveTarget struct {
	Type       ArchiveTargetType
	Identifier string
	Filename   string
}

// ArchiveFile descreve um arquivo devolvido pela API de metadados, com nome, tamanho em bytes,
// formato (MimeType) e a URL pronta para baixar.
type ArchiveFile struct {
	Filename  string  `json:"filename"`
	Size      uint64  `json:"size"`
	MimeType  *string `json:"mimeType,omitempty"`
	SourceURL string  `json:"sourceUrl"`
}

// Matches aceita só links do archive.org cujo caminho ParseTarget entende (/download/...);
// páginas comuns do site, como a busca ou a home, ficam de fora.
func (p ArchiveProvider) Matches(rawURL string) bool {
	if !HostMatches(rawURL, archiveHosts) {
		return false
	}
	return p.ParseTarget(rawURL) != nil
}

// ParseTarget lê o caminho e distingue /download/<id> (item) de /download/<id>/<arquivo>
// (arquivo); o nome do arquivo é decodificado com url.PathUnescape e vira nil se o formato
// não casar com nenhum dos dois.
func (p ArchiveProvider) ParseTarget(rawURL string) *ArchiveTarget {
	if !HostMatches(rawURL, archiveHosts) {
		return nil
	}
	segs := PathSegments(rawURL)
	switch {
	case len(segs) == 2 && segs[0] == "download" && segs[1] != "":
		return &ArchiveTarget{Type: ArchiveItem, Identifier: segs[1]}
	case len(segs) >= 3 && segs[0] == "download" && segs[1] != "" && segs[2] != "":
		decoded, _ := url.PathUnescape(segs[2])
		if decoded == "" {
			decoded = segs[2]
		}
		return &ArchiveTarget{Type: ArchiveFileKind, Identifier: segs[1], Filename: decoded}
	default:
		return nil
	}
}

// archiveFileURL monta o endereço de download do arquivo dentro do item, escapando as duas
// partes do caminho para suportar espaços e acentos.
func archiveFileURL(identifier, filename string) string {
	return fmt.Sprintf("https://archive.org/download/%s/%s", url.PathEscape(identifier), url.PathEscape(filename))
}

// ItemFiles busca os metadados do item na API do Internet Archive e devolve a lista de
// arquivos prontos para download (sem subpastas, sem arquivos internos do próprio Archive e
// sem tamanho zero); quando o item tem arquivos "original", só eles ficam.
func (p ArchiveProvider) ItemFiles(client *http.Client, identifier string) ([]ArchiveFile, error) {
	metadata, err := fetchArchiveMetadata(client, identifier)
	if err != nil {
		return nil, err
	}
	filesRaw, ok := metadata["files"].([]interface{})
	if !ok {
		return nil, fmt.Errorf("Internet Archive não retornou arquivos para este item")
	}
	return parseArchiveFiles(filesRaw, identifier), nil
}

// fetchArchiveMetadata faz o GET em /metadata/<id>, limita a leitura a 4 MiB e converte o
// corpo em JSON; qualquer falha HTTP ou de JSON vira erro com o contexto do Archive.
func fetchArchiveMetadata(client *http.Client, identifier string) (map[string]interface{}, error) {
	resp, err := client.Get(fmt.Sprintf("https://archive.org/metadata/%s", url.PathEscape(identifier)))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Internet Archive HTTP %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	var metadata map[string]interface{}
	if err := json.Unmarshal(body, &metadata); err != nil {
		return nil, err
	}
	return metadata, nil
}

// parseArchiveFiles converte a lista JSON de arquivos em ArchiveFile, filtrando pastas,
// derivados internos (__ia_*, _meta.xml, _meta.sqlite) e tamanho zero; se algum arquivo tem
// source "original", apenas os originais são devolvidos.
func parseArchiveFiles(filesRaw []interface{}, identifier string) []ArchiveFile {
	var entries []ArchiveFile
	hasOriginal := false
	for _, entry := range filesRaw {
		m, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		if archiveEntryIsOriginal(m) {
			hasOriginal = true
		}
	}
	for _, entry := range filesRaw {
		m, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		name = strings.TrimSpace(name)
		if name == "" || strings.HasSuffix(name, "/") || strings.HasPrefix(name, "__ia_") || name == fmt.Sprintf("%s_meta.xml", identifier) || name == fmt.Sprintf("%s_meta.sqlite", identifier) {
			continue
		}
		size := archiveEntrySize(m["size"])
		if size == 0 {
			continue
		}
		source, _ := m["source"].(string)
		if hasOriginal && source != "original" {
			continue
		}
		var mime *string
		if f, ok := m["format"].(string); ok && f != "" {
			mime = &f
		}
		entries = append(entries, ArchiveFile{
			Filename:  SanitizeFilename(name, "arquivo_archive"),
			Size:      size,
			MimeType:  mime,
			SourceURL: archiveFileURL(identifier, name),
		})
	}
	return entries
}

// archiveEntryIsOriginal diz se a entrada JSON tem source "original", o que leva
// parseArchiveFiles a descartar os derivados criados pelo próprio Internet Archive.
func archiveEntryIsOriginal(entry map[string]interface{}) bool {
	source, _ := entry["source"].(string)
	return source == "original"
}

// archiveEntrySize lê o campo size, que a API manda como número ou texto, e devolve 0 quando
// o valor falta ou não é numérico.
func archiveEntrySize(raw interface{}) uint64 {
	switch v := raw.(type) {
	case float64:
		return uint64(v)
	case string:
		var size uint64
		fmt.Sscanf(v, "%d", &size)
		return size
	case int:
		return uint64(v)
	default:
		return 0
	}
}

// FetchFileInfo devolve os metadados do link: no arquivo único procura o nome na lista e o
// devolve sozinho; no item soma o tamanho de todos os arquivos e devolve a pasta com filhos.
func (p ArchiveProvider) FetchFileInfo(client *http.Client, rawURL string) (string, uint64, bool, []ArchiveFile, error) {
	target := p.ParseTarget(rawURL)
	if target == nil {
		return "", 0, false, nil, fmt.Errorf("URL do Internet Archive inválida")
	}
	files, err := p.ItemFiles(client, target.Identifier)
	if err != nil {
		return "", 0, false, nil, err
	}
	if target.Type == ArchiveFileKind {
		for _, f := range files {
			if f.Filename == target.Filename {
				return f.Filename, f.Size, false, []ArchiveFile{f}, nil
			}
		}
		return "", 0, false, nil, fmt.Errorf("Arquivo não encontrado no item do Internet Archive")
	}
	if len(files) == 0 {
		return "", 0, false, nil, fmt.Errorf("Item do Internet Archive não contém arquivos originais disponíveis")
	}
	total := uint64(0)
	for _, f := range files {
		total += f.Size
	}
	return SanitizeFilename(target.Identifier, "internet_archive"), total, true, files, nil
}
