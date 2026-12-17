package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
)

// Portado de backend/src/providers/pixeldrain.rs

// PixelDrainProvider implementa as regras do PixelDrain, que tem API própria para arquivos
// (/u/<id>) e listas (/l/<id>).
type PixelDrainProvider struct{}

// PixelDrainTargetType distingue um arquivo (/u/<id>) de uma lista (/l/<id>).
type PixelDrainTargetType string

const (
	// PixelDrainFile marca o link /u/<id>, que aponta para um arquivo só.
	PixelDrainFile PixelDrainTargetType = "file"
	// PixelDrainList marca o link /l/<id>, que aponta para uma lista de arquivos.
	PixelDrainList PixelDrainTargetType = "list"
)

// PixelDrainTarget é o alvo que ParseTarget extraiu da URL: tipo, id e, nas listas, o índice
// selecionado no fragmento #item=N.
type PixelDrainTarget struct {
	Type          PixelDrainTargetType
	ID            string
	SelectedIndex int
}

// Matches aceita qualquer URL de pixeldrain.com ou www.pixeldrain.com; o formato do caminho
// (/u/ ou /l/) é validado depois em ParseTarget.
func (p PixelDrainProvider) Matches(rawURL string) bool {
	return HostMatches(rawURL, []string{"pixeldrain.com", "www.pixeldrain.com"})
}

// ParseTarget lê os dois primeiros segmentos do caminho: /u/<id> vira arquivo, /l/<id> vira
// lista com o índice do fragmento, e qualquer outro formato devolve nil.
func (p PixelDrainProvider) ParseTarget(rawURL string) *PixelDrainTarget {
	if !HostMatches(rawURL, []string{"pixeldrain.com", "www.pixeldrain.com"}) {
		return nil
	}
	segments := PathSegments(rawURL)
	if len(segments) >= 2 {
		first := segments[0]
		id := segments[1]
		if first == "u" && id != "" {
			return &PixelDrainTarget{Type: PixelDrainFile, ID: id}
		}
		if first == "l" && id != "" {
			idx := p.ExtractSelectedIndex(rawURL)
			return &PixelDrainTarget{Type: PixelDrainList, ID: id, SelectedIndex: idx}
		}
	}
	return nil
}

// ExtractSelectedIndex procura item=N entre os pares do fragmento da URL e devolve N; quando
// não encontra ou não é número, devolve 0 (primeiro item da lista).
func (p PixelDrainProvider) ExtractSelectedIndex(rawURL string) int {
	u := ParseURL(rawURL)
	if u == nil {
		return 0
	}
	fragment := u.Fragment
	for _, part := range strings.Split(fragment, "&") {
		if strings.HasPrefix(part, "item=") {
			var v int
			if _, err := fmt.Sscanf(part[5:], "%d", &v); err == nil {
				return v
			}
		}
	}
	return 0
}

// FetchFileInfo consulta /api/file/<id>/info e devolve o JSON cru do arquivo; status HTTP
// 400 ou maior vira erro.
func (p PixelDrainProvider) FetchFileInfo(client *http.Client, id string) (map[string]interface{}, error) {
	u := fmt.Sprintf("https://pixeldrain.com/api/file/%s/info", id)
	resp, err := client.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("pixeldrain file info %d", resp.StatusCode)
	}
	var data map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}

// FetchListInfo consulta /api/list/<id> e devolve o JSON cru da lista, com nome, tamanho e os
// arquivos que a compõem.
func (p PixelDrainProvider) FetchListInfo(client *http.Client, id string) (map[string]interface{}, error) {
	u := fmt.Sprintf("https://pixeldrain.com/api/list/%s", id)
	resp, err := client.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("pixeldrain list info %d", resp.StatusCode)
	}
	var data map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}

// PlanDownload resolve uma URL /u/{id} para o arquivo da API.
// apiBase vazio usa https://pixeldrain.com. Uma lista não baixa aqui:
// cada item teria a própria URL e esse passo ainda não existe.
func (p PixelDrainProvider) PlanDownload(ctx context.Context, client *http.Client, rawURL, apiBase string) (string, uint64, string, error) {
	target := p.ParseTarget(rawURL)
	if target == nil || target.ID == "" {
		return "", 0, "", fmt.Errorf("URL do PixelDrain inválida")
	}
	if target.Type == PixelDrainList {
		return "", 0, "", fmt.Errorf("lista do PixelDrain ainda não baixa arquivo por arquivo")
	}
	if client == nil {
		client = http.DefaultClient
	}
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = "https://pixeldrain.com"
	}
	infoURL := base + "/api/file/" + url.PathEscape(target.ID) + "/info"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, infoURL, nil)
	if err != nil {
		return "", 0, "", fmt.Errorf("montar info do PixelDrain: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, "", fmt.Errorf("consultar PixelDrain: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", 0, "", fmt.Errorf("pixeldrain file info %d", resp.StatusCode)
	}
	var info struct {
		Name string `json:"name"`
		Size uint64 `json:"size"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return "", 0, "", fmt.Errorf("ler info do PixelDrain: %w", err)
	}
	return safePixelName(info.Name), info.Size, base + "/api/file/" + url.PathEscape(target.ID), nil
}

// safePixelName limpa o nome vindo da API com filepath.Base e troca vazio, ponto, dois pontos
// ou a barra do sistema por arquivo_pixeldrain.
func safePixelName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." || name == string(filepath.Separator) {
		return "arquivo_pixeldrain"
	}
	return name
}
