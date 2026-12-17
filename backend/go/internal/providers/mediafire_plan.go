package providers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// PlanDownload lê a página /file/ e devolve o link direto do botão de download.
// apiBase vazio busca o MediaFire de verdade. Com base preenchida, a página
// de teste troca só o host. Pasta é recusada: o motor ainda grava um arquivo só.
func (p MediaFireProvider) PlanDownload(ctx context.Context, client *http.Client, rawURL, apiBase string) (string, uint64, string, error) {
	if p.IsFolderURL(rawURL) {
		return "", 0, "", fmt.Errorf("pasta do MediaFire ainda não baixa arquivo por arquivo")
	}
	if !p.Matches(rawURL) {
		return "", 0, "", fmt.Errorf("URL do MediaFire inválida")
	}
	page, err := mediaFirePage(rawURL, apiBase)
	if err != nil {
		return "", 0, "", err
	}
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
	if err != nil {
		return "", 0, "", fmt.Errorf("montar página do MediaFire: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, "", fmt.Errorf("abrir página do MediaFire: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", 0, "", fmt.Errorf("página do MediaFire respondeu %s", resp.Status)
	}
	html, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", 0, "", fmt.Errorf("ler página do MediaFire: %w", err)
	}
	link := p.ExtractDirectLink(string(html))
	if link == nil || *link == "" {
		return "", 0, "", fmt.Errorf("link de download não encontrado na página do MediaFire")
	}
	name := "arquivo_mediafire"
	if fromURL := p.ExtractFilenameFromURL(rawURL); fromURL != nil {
		name = SanitizeFilename(*fromURL, "arquivo_mediafire")
	}
	return name, mediaFireSize(ctx, client, *link), *link, nil
}

// mediaFirePage troca só esquema e host da URL pelo apiBase de teste, preservando caminho e
// consulta; com apiBase vazio devolve a URL original.
func mediaFirePage(rawURL, apiBase string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		return rawURL, nil
	}
	page, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("URL do MediaFire inválida: %w", err)
	}
	replacement, err := url.Parse(base)
	if err != nil || replacement.Host == "" {
		return "", fmt.Errorf("base do MediaFire inválida")
	}
	page.Scheme = replacement.Scheme
	page.Host = replacement.Host
	return page.String(), nil
}

// mediaFireSize faz um HEAD no link direto para descobrir o tamanho do arquivo; falha de
// rede ou ausência de Content-Length devolvem 0 sem interromper o plano de download.
func mediaFireSize(ctx context.Context, client *http.Client, rawURL string) uint64 {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return 0
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.ContentLength > 0 {
		return uint64(resp.ContentLength)
	}
	return 0
}
