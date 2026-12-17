package providers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Portado de backend/src/providers/drime.rs — Drime cloud share API.

// DrimeProvider implementa as regras do Drime, que expõe uma API de links compartilhados em
// app.drime.cloud e aceita também o encurtador dri.me.
type DrimeProvider struct{}

// DrimeFileInfo descreve um filho de pasta do Drime: nome, tamanho em bytes, MIME e a URL
// da API que representa o arquivo, quando o id veio no JSON.
type DrimeFileInfo struct {
	Filename  string  `json:"filename"`
	Size      uint64  `json:"size"`
	MimeType  *string `json:"mimeType,omitempty"`
	SourceURL *string `json:"sourceUrl,omitempty"`
}

// Matches aceita o link de compartilhamento app.drime.cloud/drive/s/<hash> e o encurtado
// dri.me/<hash>, conferindo host e formato do caminho.
func (p DrimeProvider) Matches(rawURL string) bool {
	if HostMatches(rawURL, []string{"app.drime.cloud"}) {
		segs := PathSegments(rawURL)
		return len(segs) >= 3 && segs[0] == "drive" && segs[1] == "s"
	}
	// dri.me/<hash> é o link curto do Drime (drime.rs matches).
	if HostMatches(rawURL, []string{"dri.me", "www.dri.me"}) {
		return len(PathSegments(rawURL)) >= 1
	}
	return false
}

// ExtractShareHash devolve o hash do compartilhamento tanto depois de /drive/s/ quanto como
// único segmento em dri.me; corta query string, fragmento e barras extras, e devolve nil sem hash.
func (p DrimeProvider) ExtractShareHash(rawURL string) *string {
	if pos := strings.Index(rawURL, "/drive/s/"); pos >= 0 {
		after := rawURL[pos+9:]
		hash := strings.Split(strings.Split(strings.Split(after, "?")[0], "#")[0], "/")[0]
		hash = strings.TrimSpace(hash)
		if hash == "" {
			return nil
		}
		return &hash
	}
	if HostMatches(rawURL, []string{"dri.me", "www.dri.me"}) {
		segs := PathSegments(rawURL)
		if len(segs) == 0 {
			return nil
		}
		hash := strings.TrimSpace(segs[0])
		if hash == "" {
			return nil
		}
		return &hash
	}
	return nil
}

// FetchSharePage lê uma página da lista de filhos do compartilhamento na API do Drime
// (paginação por page) e devolve o JSON já decodificado em mapa.
func (p DrimeProvider) FetchSharePage(client *http.Client, shareHash string, page int) (map[string]interface{}, error) {
	url := fmt.Sprintf("https://app.drime.cloud/api/v1/shareable-links/%s?withEntries=true&page=%d&order=updated_at:desc", shareHash, page)
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Drime HTTP %d", resp.StatusCode)
	}
	var data map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}

// FetchAllFolderChildren busca a primeira página para descobrir last_page e junta os filhos
// de todas as páginas seguintes; uma falha nas páginas extras é ignorada para não descartar
// o que já veio, mas a falha da primeira página é devolvida.
func (p DrimeProvider) FetchAllFolderChildren(client *http.Client, shareHash string) (map[string]interface{}, []map[string]interface{}, error) {
	firstPage, err := p.FetchSharePage(client, shareHash, 1)
	if err != nil {
		return nil, nil, err
	}
	var lastPage int = 1
	if fc, ok := firstPage["folderChildren"].(map[string]interface{}); ok {
		if lp, ok := fc["last_page"].(float64); ok {
			lastPage = int(lp)
		}
	}
	var children []map[string]interface{}
	if fc, ok := firstPage["folderChildren"].(map[string]interface{}); ok {
		if arr, ok := fc["data"].([]interface{}); ok {
			for _, item := range arr {
				if m, ok := item.(map[string]interface{}); ok {
					children = append(children, m)
				}
			}
		}
	}
	for page := 2; page <= lastPage; page++ {
		j, err := p.FetchSharePage(client, shareHash, page)
		if err != nil {
			continue
		}
		if fc, ok := j["folderChildren"].(map[string]interface{}); ok {
			if arr, ok := fc["data"].([]interface{}); ok {
				for _, item := range arr {
					if m, ok := item.(map[string]interface{}); ok {
						children = append(children, m)
					}
				}
			}
		}
	}
	return firstPage, children, nil
}

// drimeChildToInfo converte uma entrada JSON de folderChildren no DrimeFileInfo, usando
// arquivo_drime como nome reserva e montando a URL da API só quando o id existe.
func drimeChildToInfo(child map[string]interface{}) DrimeFileInfo {
	name, _ := child["name"].(string)
	if name == "" {
		name = "arquivo_drime"
	}
	var size uint64
	switch v := child["file_size"].(type) {
	case float64:
		size = uint64(v)
	case int:
		size = uint64(v)
	}
	var mime *string
	if m, ok := child["mime"].(string); ok && m != "" {
		mime = &m
	}
	var sourceURL *string
	if id, ok := child["id"].(float64); ok {
		u := fmt.Sprintf("https://app.drime.cloud/api/v1/file-entries/%d", int64(id))
		sourceURL = &u
	}
	return DrimeFileInfo{Filename: name, Size: size, MimeType: mime, SourceURL: sourceURL}
}

// FileInfo busca o compartilhamento e devolve o resultado conforme o tipo da entrada: pasta
// vira lista de arquivos (subpastas são ignoradas) com o tamanho somado; arquivo único devolve
// nome e tamanho sem filhos.
func (p DrimeProvider) FileInfo(client *http.Client, rawURL string) (string, uint64, bool, []DrimeFileInfo, error) {
	shareHash := p.ExtractShareHash(rawURL)
	if shareHash == nil {
		return "", 0, false, nil, fmt.Errorf("URL do Drime inválida: %s", rawURL)
	}
	page, children, err := p.FetchAllFolderChildren(client, *shareHash)
	if err != nil {
		return "", 0, false, nil, err
	}
	link, _ := page["link"].(map[string]interface{})
	entry, _ := link["entry"].(map[string]interface{})
	entryType, _ := entry["type"].(string)
	if entryType == "folder" {
		var mapped []DrimeFileInfo
		for _, child := range children {
			if t, _ := child["type"].(string); t == "folder" {
				continue
			}
			mapped = append(mapped, drimeChildToInfo(child))
		}
		total := uint64(0)
		for _, c := range mapped {
			total += c.Size
		}
		name, _ := entry["name"].(string)
		if name == "" {
			name = "pasta_drime"
		}
		return SanitizeFilename(name, "pasta_drime"), total, true, mapped, nil
	}
	// single file
	name, _ := entry["name"].(string)
	if name == "" {
		name = "arquivo_drime"
	}
	var size uint64
	switch v := entry["file_size"].(type) {
	case float64:
		size = uint64(v)
	}
	return SanitizeFilename(name, "arquivo_drime"), size, false, nil, nil
}

// OpenDownloadResponse abre o GET do arquivo; com bytes já baixados manda Range e devolve se o
// servidor respondeu 206. Se o Range foi recusado (400/416), refaz a requisição sem Range e
// sinaliza que o corpo começa do zero.
func (p DrimeProvider) OpenDownloadResponse(client *http.Client, entryID, shareID int64, existingBytes uint64) (*http.Response, bool, error) {
	endpoint := fmt.Sprintf("https://app.drime.cloud/api/v1/file-entries/%d?shareable_link=%d", entryID, shareID)
	req, _ := http.NewRequest("GET", endpoint, nil)
	if existingBytes > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existingBytes))
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	if existingBytes > 0 && resp.StatusCode == 206 {
		return resp, true, nil
	}
	if existingBytes > 0 && (resp.StatusCode == 400 || resp.StatusCode == 416) {
		resp.Body.Close()
		req2, _ := http.NewRequest("GET", endpoint, nil)
		resp2, err := client.Do(req2)
		if err != nil {
			return nil, false, err
		}
		if resp2.StatusCode >= 400 {
			return nil, false, fmt.Errorf("Drime HTTP %d", resp2.StatusCode)
		}
		return resp2, false, nil
	}
	if resp.StatusCode >= 400 {
		return nil, false, fmt.Errorf("Drime HTTP %d", resp.StatusCode)
	}
	return resp, false, nil
}
