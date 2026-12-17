package providers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// PlanDownload resolve um arquivo público do Drive. apiBase vazio usa
// drive.google.com. Pasta fica de fora: o motor ainda grava um destino só.
func (p GDriveProvider) PlanDownload(ctx context.Context, client *http.Client, rawURL, apiBase string) (string, uint64, string, error) {
	if p.IsFolderURL(rawURL) {
		return "", 0, "", fmt.Errorf("pasta do Google Drive ainda não baixa arquivo por arquivo")
	}
	id := p.ExtractID(rawURL)
	if id == nil || *id == "" {
		return "", 0, "", fmt.Errorf("URL do Google Drive inválida")
	}
	if client == nil {
		client = http.DefaultClient
	}
	initial := p.driveDownloadURL(*id, apiBase)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, initial, nil)
	if err != nil {
		return "", 0, "", fmt.Errorf("montar download do Google Drive: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, "", fmt.Errorf("abrir Google Drive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", 0, "", fmt.Errorf("Google Drive respondeu %s", resp.Status)
	}
	if isBinaryResponse(resp) {
		name := "gdrive_" + *id
		if fromHeader := filenameFromDisposition(resp.Header.Get("Content-Disposition")); fromHeader != "" {
			name = SanitizeFilename(fromHeader, name)
		}
		return name, contentLength(resp), initial, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", 0, "", fmt.Errorf("ler página do Google Drive: %w", err)
	}
	html := string(body)
	name, size := p.ExtractWarningPageMetadata(html, *id)
	confirm := p.ExtractConfirmDownloadURL(html)
	if confirm == nil || *confirm == "" {
		return "", 0, "", fmt.Errorf("Google Drive não expôs o link final de confirmação")
	}
	return SanitizeFilename(name, "gdrive_"+*id), size, *confirm, nil
}

func (p GDriveProvider) driveDownloadURL(id, apiBase string) string {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = "https://drive.google.com"
	}
	return base + "/uc?export=download&id=" + url.QueryEscape(id)
}

// filenameFromDisposition extrai o valor entre aspas de  filename="..." no cabeçalho
// Content-Disposition; sem o par de aspas devolve string vazia.
func filenameFromDisposition(header string) string {
	const marker = `filename="`
	pos := strings.Index(header, marker)
	if pos < 0 {
		return ""
	}
	rest := header[pos+len(marker):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		return ""
	}
	return rest[:end]
}

// contentLength devolve o Content-Length positivo como uint64 e zero quando o servidor não
// informou o tamanho.
func contentLength(resp *http.Response) uint64 {
	if resp.ContentLength > 0 {
		return uint64(resp.ContentLength)
	}
	return 0
}
