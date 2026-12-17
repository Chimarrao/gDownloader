package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// PlanDownload resolve um link /d/{id} com um único arquivo.
// apiBase vazio usa https://api.gofile.io. Com base preenchida (teste),
// a sessão de convidado não entra no cache global.
// Pasta com mais de um arquivo é recusada: o motor ainda grava um destino só.
func (p GofileProvider) PlanDownload(ctx context.Context, client *http.Client, rawURL, apiBase string) (string, uint64, string, string, error) {
	contentID := p.ContentID(rawURL)
	if contentID == nil {
		return "", 0, "", "", fmt.Errorf("URL do Gofile inválida")
	}
	if client == nil {
		client = http.DefaultClient
	}
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	custom := base != ""
	if !custom {
		base = "https://api.gofile.io"
	}
	token, err := p.gofileToken(ctx, client, base, custom)
	if err != nil {
		return "", 0, "", "", err
	}
	data, err := p.gofileContents(ctx, client, base, token, *contentID)
	if err != nil && !custom && (strings.Contains(err.Error(), "notPremium") || strings.Contains(err.Error(), "expirado")) {
		p.InvalidateToken()
		token, err = p.gofileToken(ctx, client, base, false)
		if err != nil {
			return "", 0, "", "", err
		}
		data, err = p.gofileContents(ctx, client, base, token, *contentID)
	}
	if err != nil {
		return "", 0, "", "", err
	}
	files := p.CollectFiles(data)
	if len(files) == 0 {
		return "", 0, "", "", fmt.Errorf("Gofile: nenhum arquivo encontrado neste link")
	}
	if len(files) != 1 {
		return "", 0, "", "", fmt.Errorf("pasta do Gofile ainda não baixa arquivo por arquivo")
	}
	file := files[0]
	if file.Link == "" {
		return "", 0, "", "", fmt.Errorf("Gofile: o arquivo não trouxe o link de download")
	}
	return SanitizeFilename(file.Name, "gofile"), file.Size, file.Link, token, nil
}

func (p GofileProvider) gofileToken(ctx context.Context, client *http.Client, base string, custom bool) (string, error) {
	if !custom {
		return p.Token(client)
	}
	return createGofileToken(ctx, client, base)
}

// createGofileToken cria uma sessão de convidado com POST em /accounts e devolve o token;
// só é usado com base de teste para não sujar o cache global de sessão.
func createGofileToken(ctx context.Context, client *http.Client, base string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/accounts", nil)
	if err != nil {
		return "", fmt.Errorf("montar sessão do Gofile: %w", err)
	}
	req.Header.Set("User-Agent", gofileUA)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("criar sessão do Gofile: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("Gofile: falha ao criar sessão de convidado HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("ler sessão do Gofile: %w", err)
	}
	var data struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return "", fmt.Errorf("ler sessão do Gofile: %w", err)
	}
	if data.Data.Token == "" {
		return "", fmt.Errorf("Gofile: falha ao criar a sessão de convidado")
	}
	return data.Data.Token, nil
}

// gofileContents lê /contents/<id> com o token da sessão e traduz o status da API:
// "ok" devolve o campo data, "error-rateLimit" vira RATE_LIMIT com espera de 120s e
// "error-notPremium" vira o aviso de sessão de convidado expirada.
func (p GofileProvider) gofileContents(ctx context.Context, client *http.Client, base, token, contentID string) (map[string]interface{}, error) {
	endpoint := base + "/contents/" + contentID + "?contentFilter=&page=1&pageSize=1000&sortField=name&sortDirection=1"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("montar contents do Gofile: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Website-Token", p.WebsiteToken(token))
	req.Header.Set("X-BL", "en-US")
	req.Header.Set("User-Agent", gofileUA)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("consultar Gofile: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("ler contents do Gofile: %w", err)
	}
	var data map[string]interface{}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("ler contents do Gofile: %w", err)
	}
	switch data["status"] {
	case "ok":
		payload, ok := data["data"].(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("Gofile: resposta ok sem data")
		}
		return payload, nil
	case "error-rateLimit":
		return nil, fmt.Errorf("RATE_LIMIT:120:Gofile limitou as requisições. Retry automático agendado.")
	case "error-notPremium":
		return nil, fmt.Errorf("Gofile rejeitou a sessão de convidado (token do site expirado). Tente novamente mais tarde.")
	default:
		if status, ok := data["status"].(string); ok && status != "" {
			return nil, fmt.Errorf("Gofile respondeu: %s", status)
		}
		return nil, fmt.Errorf("Gofile: resposta inesperada da API")
	}
}
