package sites

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// PlanDownload lê a página /file/ e devolve o link direto do botão.
// Pasta não passa por aqui: ListFolder guarda a página e OpenDownload
// resolve o href na hora de gravar. apiBase vazio usa o host colado pelo usuário.
func (p MediaFireProvider) PlanDownload(ctx context.Context, client *http.Client, rawURL, apiBase string) (string, uint64, string, error) {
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

// OpenDownload abre a página normal_download e devolve o href do botão.
// apiBase troca só o host, para o teste não sair do httptest. A página real
// fica guardada no plano; este passo roda imediatamente antes do Fetch.
func (p MediaFireProvider) OpenDownload(ctx context.Context, client *http.Client, pageURL, apiBase string) (string, error) {
	page, err := mediaFirePage(pageURL, apiBase)
	if err != nil {
		return "", err
	}
	return p.ResolveDirectDownloadURL(ctx, client, page)
}

// ResolveDirectDownloadURL baixa o HTML e procura o botão. Sem href http,
// o texto é o mesmo que o provider Rust mostrava na interface.
func (p MediaFireProvider) ResolveDirectDownloadURL(ctx context.Context, client *http.Client, pageURL string) (string, error) {
	client = mediaFireClient(client)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	html, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	if link := p.ExtractDirectLink(string(html)); link != nil && *link != "" {
		return *link, nil
	}
	return "", fmt.Errorf("link de download não encontrado na página do MediaFire")
}

// mediaFirePage troca esquema e host quando há servidor de teste. A base
// vazia cai em GDL_MEDIAFIRE_API; sem os dois, a URL colada segue intacta.
func mediaFirePage(rawURL, apiBase string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(os.Getenv("GDL_MEDIAFIRE_API")), "/")
	}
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

// mediaFireSize faz HEAD no link direto. Falha de rede ou ausência de
// Content-Length devolvem 0 e o download segue sem tamanho declarado.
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
