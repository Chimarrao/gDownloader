package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"gdownloader-go/internal/models"
)

// DrimeProvider baixa links de compartilhamento do Drime (app.drime.cloud/drive/s/<hash> e o
// encurtador dri.me/<hash>). A API pública lista a pasta página a página e entrega cada arquivo
// em /api/v1/file-entries/<id>?shareable_link=<hash do compartilhamento>. O site só libera o arquivo
// (com um redirecionamento para o armazenamento) quando o parâmetro é o HASH do link; com o id
// numérico do compartilhamento, que o app usava, o servidor responde 403 "This action is unauthorized".
type DrimeProvider struct{}

// drimeDefaultBase é o site real; GDL_DRIME_API aponta o e2e para um servidor local.
const drimeDefaultBase = "https://app.drime.cloud"

// DrimeFile é um arquivo do compartilhamento. SourceURL é o link individual que a interface devolve
// na seleção; FetchURL é de onde os bytes saem (precisa do id do compartilhamento).
type DrimeFile struct {
	Name      string
	Size      uint64
	MimeType  *string
	SourceURL string
	FetchURL  string
}

// DrimeShare é o conteúdo de um link: um arquivo único (Folder falso, um item em Files) ou uma
// pasta (subpastas são ignoradas: só os arquivos dela).
type DrimeShare struct {
	Name   string
	Folder bool
	Files  []DrimeFile
}

// Matches aceita app.drime.cloud/drive/s/<hash> e dri.me/<hash>.
func (p DrimeProvider) Matches(rawURL string) bool {
	if HostMatches(rawURL, []string{"app.drime.cloud"}) {
		segments := PathSegments(rawURL)
		return len(segments) >= 3 && segments[0] == "drive" && segments[1] == "s"
	}
	if HostMatches(rawURL, []string{"dri.me", "www.dri.me"}) {
		return len(PathSegments(rawURL)) >= 1
	}
	return false
}

// ExtractShareHash devolve o hash do compartilhamento (depois de /drive/s/, ou o único segmento
// do dri.me), sem query, fragmento nem barras. Nil se não houver.
func (p DrimeProvider) ExtractShareHash(rawURL string) *string {
	var hash string
	if _, after, found := strings.Cut(rawURL, "/drive/s/"); found {
		hash = strings.Split(strings.Split(strings.Split(after, "?")[0], "#")[0], "/")[0]
	} else if HostMatches(rawURL, []string{"dri.me", "www.dri.me"}) {
		if segments := PathSegments(rawURL); len(segments) > 0 {
			hash = segments[0]
		}
	}
	if hash = strings.TrimSpace(hash); hash == "" {
		return nil
	}
	return &hash
}

// Share lê o compartilhamento (todas as páginas da pasta) e monta a lista de arquivos.
func (p DrimeProvider) Share(ctx context.Context, client *http.Client, rawURL, apiBase string) (DrimeShare, error) {
	hash := p.ExtractShareHash(rawURL)
	if hash == nil {
		return DrimeShare{}, fmt.Errorf("URL do Drime inválida: %s", rawURL)
	}
	base := baseURL(apiBase, "GDL_DRIME_API", drimeDefaultBase)
	first, err := drimePage(ctx, client, base, *hash, 1)
	if err != nil {
		return DrimeShare{}, err
	}
	link, _ := first["link"].(map[string]any)
	entry, _ := link["entry"].(map[string]any)
	if entry["type"] != "folder" {
		return drimeSingle(entry, *hash, base), nil
	}
	children := drimeChildren(first)
	for page := 2; page <= drimeLastPage(first); page++ {
		more, err := drimePage(ctx, client, base, *hash, page)
		if err != nil {
			break // o que já veio vale mais que descartar a lista inteira
		}
		children = append(children, drimeChildren(more)...)
	}
	name, _ := entry["name"].(string)
	share := DrimeShare{Name: safeDiskName(name, "pasta_drime"), Folder: true}
	for index, child := range children {
		if child["type"] == "folder" {
			continue
		}
		share.Files = append(share.Files, drimeFile(child, *hash, base, index))
	}
	return share, nil
}

// drimePage lê uma página da lista (/api/v1/shareable-links/<hash>).
func drimePage(ctx context.Context, client *http.Client, base, hash string, page int) (map[string]any, error) {
	endpoint := fmt.Sprintf("%s/api/v1/shareable-links/%s?withEntries=true&page=%d&order=updated_at:desc", base, hash, page)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Requested-With", "XMLHttpRequest")
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		return nil, fmt.Errorf("Drime HTTP %d", response.StatusCode)
	}
	var data map[string]any
	if err := json.NewDecoder(response.Body).Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}

// drimeChildren são os itens da pasta numa página.
func drimeChildren(page map[string]any) []map[string]any {
	folder, _ := page["folderChildren"].(map[string]any)
	items, _ := folder["data"].([]any)
	var children []map[string]any
	for _, item := range items {
		if child, ok := item.(map[string]any); ok {
			children = append(children, child)
		}
	}
	return children
}

// drimeLastPage é quantas páginas a pasta tem (1 se a resposta não diz).
func drimeLastPage(page map[string]any) int {
	folder, _ := page["folderChildren"].(map[string]any)
	if last, ok := folder["last_page"].(float64); ok && last >= 1 {
		return int(last)
	}
	return 1
}

// drimeFile converte um item da pasta em arquivo para baixar.
func drimeFile(child map[string]any, shareHash, base string, index int) DrimeFile {
	fallback := fmt.Sprintf("arquivo_drime_%d", index)
	name, _ := child["name"].(string)
	size, _ := child["file_size"].(float64)
	file := DrimeFile{Name: safeDiskName(name, fallback), Size: uint64(size)}
	if mime, _ := child["mime"].(string); mime != "" {
		file.MimeType = &mime
	}
	if id, ok := child["id"].(float64); ok {
		file.SourceURL = fmt.Sprintf("%s/api/v1/file-entries/%d", drimeDefaultBase, int64(id))
		file.FetchURL = fmt.Sprintf("%s/api/v1/file-entries/%d?shareable_link=%s", base, int64(id), url.QueryEscape(shareHash))
	}
	return file
}

// drimeSingle monta o compartilhamento de um arquivo só.
func drimeSingle(entry map[string]any, shareHash, base string) DrimeShare {
	file := drimeFile(entry, shareHash, base, 0)
	if name, _ := entry["name"].(string); name == "" {
		file.Name = "arquivo_drime"
	}
	return DrimeShare{Name: file.Name, Files: []DrimeFile{file}}
}

// FileInfo descreve o link para o Capturador: pasta com um filho por arquivo, ou o arquivo.
func (p DrimeProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	share, err := p.Share(ctx, client, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	if !share.Folder {
		file := share.Files[0]
		return models.FileInfo{Filename: file.Name, Size: file.Size, MimeType: file.MimeType}, nil
	}
	var total uint64
	children := make([]models.FileChildInfo, 0, len(share.Files))
	for _, file := range share.Files {
		source := file.SourceURL
		child := models.FileChildInfo{Filename: file.Name, Size: file.Size, MimeType: file.MimeType}
		if source != "" {
			child.SourceURL = &source
		}
		children = append(children, child)
		total += file.Size
	}
	return models.FileInfo{Filename: share.Name, Size: total, IsFolder: true, Children: &children}, nil
}
