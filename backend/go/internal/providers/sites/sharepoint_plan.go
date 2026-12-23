package sites

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers/sites/engines/onedriveengine"
)

// oneDriveAuthRequired é o texto que o Rust mostrava quando o link não é um
// arquivo público: pede o link de compartilhamento, sem inventar login.
func oneDriveAuthRequired() error {
	return fmt.Errorf("UNSUPPORTED:OneDrive/SharePoint:Este link exige login (é a URL de navegação, não a de compartilhamento). Abra o item no OneDrive/SharePoint, clique em \"Compartilhar\" e cole aqui o link gerado (formato .../:f:/g/personal/... ou .../:x:/g/personal/...).")
}

// PlanDownload pede o arquivo público do OneDrive ou SharePoint com
// ?download=1. apiBase vazio usa GDL_ONEDRIVE_API e, sem os dois, o host
// do link. Página de login ou HTML devolve o mesmo texto do Rust.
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
		return "", 0, "", oneDriveAuthRequired()
	}
	name := p.FallbackFilename(downloadURL)
	if fromHeader := p.FilenameFromResponse(resp); fromHeader != nil {
		name = SanitizeFilename(*fromHeader, name)
	}
	return name, contentLength(resp), downloadURL.String(), nil
}

// FileInfo descreve o link para o Capturador. Pasta :f: lista os filhos.
// Arquivo público devolve nome e tamanho, sem filhos.
func (p SharePointProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	if onedriveengine.Matches(rawURL) {
		info, err := onedriveengine.Info(ctx, client, rawURL, apiBase)
		if err != nil {
			return models.FileInfo{}, err
		}
		info.Filename = SanitizeFilename(info.Filename, "OneDrive")
		return info, nil
	}
	name, size, _, err := p.PlanDownload(ctx, client, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	return models.FileInfo{Filename: name, Size: size}, nil
}

// sharePointPage troca só esquema e host da URL pelo apiBase de teste, preservando o caminho.
// Sem apiBase, usa GDL_ONEDRIVE_API. Sem os dois, devolve a URL original.
func sharePointPage(rawURL, apiBase string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(os.Getenv("GDL_ONEDRIVE_API")), "/")
	}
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
