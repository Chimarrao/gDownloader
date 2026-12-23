package pcloudengine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"gdownloader-go/internal/models"
)

// Resolved é a pasta pública pronta para a fila. Code é o parâmetro do link.
// O endereço dos bytes não fica aqui: getpublinkdownload devolve um token que
// expira, então a fila pede esse endereço na hora de gravar.
type Resolved struct {
	Name  string
	Code  string
	Size  uint64
	Files []ResolvedFile
}

// ResolvedFile é um arquivo achatado. FileID é o sourceUrl da seleção (o
// número que a interface manda de volta). Path conserva a subpasta.
type ResolvedFile struct {
	Name   string
	Size   uint64
	Path   string
	FileID string
}

// RequestHeader é o User-Agent de navegador. A página, a API e o GET do
// arquivo usam o mesmo, como o sidecar já fazia.
func RequestHeader() http.Header {
	header := http.Header{}
	header.Set("User-Agent", userAgent)
	return header
}

// Resolve lê a árvore do publink. apiBase vazio usa GDL_PCLOUD_API e, sem os
// dois, os hosts reais (u.pcloud.link e api.pcloud.com). Não pede o link de
// download: esse passo fica para DownloadURL.
func Resolve(ctx context.Context, rawURL, apiBase string) (Resolved, error) {
	if !Matches(rawURL) {
		return Resolved{}, fmt.Errorf("link do pCloud inválido")
	}
	code, err := extractCode(rawURL)
	if err != nil {
		return Resolved{}, err
	}
	data, err := loadPublink(ctx, code, apiBase)
	if err != nil {
		return Resolved{}, err
	}
	name, files, size, err := filesFrom(data)
	if err != nil {
		return Resolved{}, err
	}
	return Resolved{Name: name, Code: code, Size: size, Files: files}, nil
}

// Info é o /file-info da pasta. O sidecar sempre marcava isFolder, mesmo
// quando a pasta tinha um arquivo só. O nome ainda não está sanitizado: quem
// mostra na interface passa SanitizeFilename.
func Info(ctx context.Context, rawURL, apiBase string) (models.FileInfo, error) {
	resolved, err := Resolve(ctx, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	children := make([]models.FileChildInfo, 0, len(resolved.Files))
	for _, file := range resolved.Files {
		path := file.Path
		source := file.FileID
		children = append(children, models.FileChildInfo{
			Filename:  file.Name,
			Size:      file.Size,
			Path:      &path,
			SourceURL: &source,
		})
	}
	return models.FileInfo{
		Filename: resolved.Name,
		Size:     resolved.Size,
		IsFolder: true,
		Children: &children,
	}, nil
}

// DownloadURL pede o endereço temporário de um arquivo. client nil usa um
// cliente novo; a fila passa o cliente da tentativa para o Tor valer também
// nesta chamada. apiBase segue a mesma regra de Resolve.
func DownloadURL(ctx context.Context, client *http.Client, code, fileID, apiBase string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	root, scheme := downloadRoot(apiBase)
	api := fmt.Sprintf("%s?code=%s&fileid=%s", root, url.QueryEscape(code), url.QueryEscape(fileID))
	body, err := readBody(ctx, client, api)
	if err != nil {
		return "", fmt.Errorf("falha ao resolver link de download do pCloud: %w", err)
	}
	var out struct {
		Result int      `json:"result"`
		Path   string   `json:"path"`
		Hosts  []string `json:"hosts"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("resposta inválida do pCloud: %w", err)
	}
	if out.Result != 0 || len(out.Hosts) == 0 || out.Path == "" {
		return "", fmt.Errorf("pCloud recusou gerar o link de download (código %d)", out.Result)
	}
	return scheme + "://" + out.Hosts[0] + out.Path, nil
}

// loadPublink baixa a página pública e tira o objeto publinkData do HTML.
func loadPublink(ctx context.Context, code, apiBase string) (*publinkData, error) {
	page := pageRoot(apiBase) + "?code=" + url.QueryEscape(code)
	body, err := readBody(ctx, nil, page)
	if err != nil {
		return nil, fmt.Errorf("falha ao acessar o link do pCloud: %w", err)
	}
	return publinkFromBody(body)
}

// publinkFromBody acha `var publinkData = {...};` e recusa result diferente de 0.
func publinkFromBody(body []byte) (*publinkData, error) {
	match := publinkDataRe.FindSubmatch(body)
	if match == nil {
		return nil, fmt.Errorf("não foi possível ler os dados da pasta do pCloud (link inválido ou expirado)")
	}
	var data publinkData
	if err := json.Unmarshal(match[1], &data); err != nil {
		return nil, fmt.Errorf("resposta inesperada do pCloud: %w", err)
	}
	if data.Result != 0 {
		return nil, fmt.Errorf("pCloud recusou o link (código de erro %d)", data.Result)
	}
	return &data, nil
}

// filesFrom achata a árvore. Pasta sem arquivo usa o mesmo texto do sidecar.
func filesFrom(data *publinkData) (string, []ResolvedFile, uint64, error) {
	flat := flattenItems(data.Metadata.Contents, "")
	if len(flat) == 0 {
		return "", nil, 0, fmt.Errorf("pasta do pCloud vazia")
	}
	files := make([]ResolvedFile, 0, len(flat))
	var size uint64
	for _, child := range flat {
		size += child.Size
		files = append(files, ResolvedFile{
			Name: child.Filename, Size: child.Size, Path: child.Path, FileID: child.SourceURL,
		})
	}
	name := data.Metadata.Name
	if name == "" {
		name = "pCloud"
	}
	return name, files, size, nil
}

// pcloudOverride escolhe o servidor. O teste passa apiBase; o e2e usa
// GDL_PCLOUD_API. Sem os dois, a chamada vai aos hosts reais.
func pcloudOverride(apiBase string) string {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(os.Getenv("GDL_PCLOUD_API")), "/")
	}
	return base
}

// pageRoot é a página do publink. Com override, o teste serve /publink/show.
func pageRoot(apiBase string) string {
	if base := pcloudOverride(apiBase); base != "" {
		return base + "/publink/show"
	}
	return publinkPageBase
}

// downloadRoot é a API getpublinkdownload e o esquema do endereço final.
func downloadRoot(apiBase string) (string, string) {
	base := pcloudOverride(apiBase)
	if base == "" {
		return downloadAPIBase, downloadScheme
	}
	scheme := "https"
	if parsed, err := url.Parse(base); err == nil && parsed.Scheme != "" {
		scheme = parsed.Scheme
	}
	return base + "/getpublinkdownload", scheme
}

// readBody faz o GET com o User-Agent do navegador. client nil ganha timeout
// de 30 s, o mesmo do sidecar. O cliente da fila é usado como veio.
func readBody(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}
