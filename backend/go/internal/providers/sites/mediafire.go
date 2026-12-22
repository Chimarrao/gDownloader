package sites

import (
	"regexp"
	"strings"
)

// MediaFireProvider reconhece mediafire.com e www. A pasta é /folder/;
// o arquivo solto é /file/. Um host que só imita o nome não entra.
type MediaFireProvider struct{}

// MediaFireFile é um arquivo já listado na pasta. Path é o caminho relativo
// (subpasta/nome). PageURL é a página normal_download: a interface marca por
// ela, e o href do botão só é lido na hora de gravar.
type MediaFireFile struct {
	Name    string
	Path    string
	Size    uint64
	Mime    string
	PageURL string
}

// MediaFireFolder é o título sanitizado e os arquivos, inclusive os que
// estão dentro de subpasta. A lista vazia não é erro aqui: o download é
// que recusa quando não sobra arquivo.
type MediaFireFolder struct {
	Title string
	Files []MediaFireFile
}

// Matches aceita o host mediafire.com com ou sem www. O caminho não importa:
// a raiz do site também é deste provider, como no detect do Rust.
func (p MediaFireProvider) Matches(rawURL string) bool {
	return HostMatches(rawURL, []string{"mediafire.com", "www.mediafire.com"})
}

// IsFolderURL separa /folder/ de /file/. O download de pasta grava cada
// arquivo no caminho relativo; o arquivo solto continua um único dest_path.
func (p MediaFireProvider) IsFolderURL(rawURL string) bool {
	return strings.Contains(rawURL, "/folder/")
}

// ExtractFolderKey pega o segmento logo depois de /folder/ e corta barra,
// consulta e fragmento. Sem esse trecho, ou com ele vazio, não há chave.
func (p MediaFireProvider) ExtractFolderKey(rawURL string) *string {
	pos := strings.Index(rawURL, "/folder/")
	if pos < 0 {
		return nil
	}
	after := rawURL[pos+len("/folder/"):]
	key := strings.Split(after, "/")[0]
	key = strings.Split(key, "?")[0]
	key = strings.Split(key, "#")[0]
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	return &key
}

// ExtractSelectedSubfolderKey lê o fragmento (#folderkey). O Rust só troca
// a raiz por esse valor se a API disser que ele é filho direto.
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

// ExtractFilenameFromURL lê /file/<quickkey>/<nome>. O nome volta cru:
// o file-info mostra o que está na URL, e a sanitização fica para o disco.
func (p MediaFireProvider) ExtractFilenameFromURL(rawURL string) *string {
	pos := strings.Index(rawURL, "/file/")
	if pos < 0 {
		return nil
	}
	var segments []string
	for _, part := range strings.Split(rawURL[pos+len("/file/"):], "/") {
		if part != "" {
			segments = append(segments, part)
		}
	}
	if len(segments) < 2 {
		return nil
	}
	filename := strings.TrimSpace(segments[1])
	if filename == "" {
		return nil
	}
	return &filename
}

var downloadButtonRe = regexp.MustCompile(`id="downloadButton"[^>]*href="([^"]+)"`)
var downloadButtonHrefFirstRe = regexp.MustCompile(`href="([^"]+)"[^>]*id="downloadButton"`)
var anchorRe = regexp.MustCompile(`<a[^>]+href="([^"]+)"`)

// ExtractDirectLink prefere o href do #downloadButton, com o id antes ou
// depois do href. O scraper do Rust não liga para a ordem dos atributos.
// Sem um http ali, aceita um <a> de mediafire.com com /get/ ou /download/.
func (p MediaFireProvider) ExtractDirectLink(html string) *string {
	href := ""
	if match := downloadButtonRe.FindStringSubmatch(html); len(match) > 1 {
		href = match[1]
	} else if match := downloadButtonHrefFirstRe.FindStringSubmatch(html); len(match) > 1 {
		href = match[1]
	}
	if strings.HasPrefix(href, "http") {
		return &href
	}
	for _, match := range anchorRe.FindAllStringSubmatch(html, -1) {
		href := match[1]
		if !strings.HasPrefix(href, "http") {
			continue
		}
		parsed := ParseURL(href)
		if parsed == nil {
			continue
		}
		host := parsed.Hostname()
		own := host == "mediafire.com" || strings.HasSuffix(host, ".mediafire.com")
		if own && (strings.Contains(href, "/get/") || strings.Contains(href, "/download/")) {
			return &href
		}
	}
	return nil
}
