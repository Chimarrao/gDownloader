package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// PlanDownload pede o arquivo público do OneDrive ou SharePoint com
// ?download=1. apiBase vazio usa o host do link. Login e página HTML
// continuam sem suporte, como no Rust.
func (p SharePointProvider) PlanDownload(ctx context.Context, client *http.Client, rawURL, apiBase string) (string, uint64, string, error) {
	if !p.Matches(rawURL) {
		return "", 0, "", fmt.Errorf("URL do OneDrive/SharePoint inválida")
	}
	page, err := sharePointPage(rawURL, apiBase)
	if err != nil {
		return "", 0, "", err
	}
	downloadURL, err := p.BuildDownloadURL(page)
	if err != nil {
		return "", 0, "", err
	}
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL.String(), nil)
	if err != nil {
		return "", 0, "", fmt.Errorf("montar download do OneDrive: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, "", fmt.Errorf("abrir OneDrive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", 0, "", fmt.Errorf("OneDrive/SharePoint HTTP %d", resp.StatusCode)
	}
	finalURL := resp.Request.URL
	if finalURL == nil {
		finalURL = downloadURL
	}
	if p.LooksLikeLogin(finalURL) || !p.IsBinaryResponse(resp) {
		return "", 0, "", fmt.Errorf("link do OneDrive/SharePoint não é um arquivo público")
	}
	name := p.FallbackFilename(downloadURL)
	if fromHeader := p.FilenameFromResponse(resp); fromHeader != nil {
		name = SanitizeFilename(*fromHeader, name)
	}
	return name, contentLength(resp), downloadURL.String(), nil
}

// sharePointPage troca só esquema e host da URL pelo apiBase de teste, preservando o caminho;
// base vazia devolve a URL original e base sem host vira erro.
func sharePointPage(rawURL, apiBase string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		return rawURL, nil
	}
	page, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("URL do OneDrive/SharePoint inválida: %w", err)
	}
	replacement, err := url.Parse(base)
	if err != nil || replacement.Host == "" {
		return "", fmt.Errorf("base do OneDrive inválida")
	}
	page.Scheme = replacement.Scheme
	page.Host = replacement.Host
	return page.String(), nil
}
