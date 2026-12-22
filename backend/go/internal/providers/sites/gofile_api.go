package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// gofileNode é um nó de /contents. Name, ID e Link são ponteiros para
// distinguir campo ausente de string vazia, como o as_str() do Rust.
type gofileNode struct {
	Type     string                `json:"type"`
	ID       *string               `json:"id"`
	Name     *string               `json:"name"`
	Size     uint64                `json:"size"`
	Link     *string               `json:"link"`
	Mime     string                `json:"mimetype"`
	Children map[string]gofileNode `json:"children"`
}

type gofileRaw struct {
	id, name, link, mime string
	size                 uint64
}

type gofileLoaded struct {
	id          string
	token       string
	folder      bool
	folderTitle string
	files       []gofileRaw
}

// gofileClient é o cliente das consultas de metadado quando o chamador não
// passou um. O arquivo em si usa o cliente da fila, que honra pausa e Tor.
func gofileClient(client *http.Client) *http.Client {
	if client != nil {
		return client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// createGofileToken abre uma sessão de convidado. Não usa o cache: quem chama
// decide se o token pode ser reaproveitado.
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

// cachedGofileToken devolve a sessão das últimas 6 horas ou cria outra e guarda.
// base aqui é sempre a API real: servidor de teste não passa por esta função.
func cachedGofileToken(ctx context.Context, client *http.Client, base string) (string, error) {
	gofileTokenMu.Lock()
	cached := gofileCachedToken
	fresh := cached != "" && time.Since(gofileTokenAt) < gofileTokenTTL
	gofileTokenMu.Unlock()
	if fresh {
		return cached, nil
	}
	token, err := createGofileToken(ctx, client, base)
	if err != nil {
		return "", err
	}
	gofileTokenMu.Lock()
	gofileCachedToken = token
	gofileTokenAt = time.Now()
	gofileTokenMu.Unlock()
	return token, nil
}

// gofileSession escolhe cache ou sessão nova. custom (teste ou GDL_GOFILE_API)
// nunca lê nem grava o cache, senão o token do servidor falso vazaria para o site real.
func gofileSession(ctx context.Context, client *http.Client, base string, custom bool) (string, error) {
	if custom {
		return createGofileToken(ctx, client, base)
	}
	return cachedGofileToken(ctx, client, base)
}

// gofileContents lê /contents/<id>. O status "ok" devolve o nó; rate limit e
// sessão recusada viram os mesmos textos que o Rust mostra na interface.
func gofileContents(ctx context.Context, client *http.Client, base, token, contentID string, website string) (gofileNode, error) {
	endpoint := base + "/contents/" + contentID + "?contentFilter=&page=1&pageSize=1000&sortField=name&sortDirection=1"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return gofileNode{}, fmt.Errorf("montar contents do Gofile: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Website-Token", website)
	req.Header.Set("X-BL", "en-US")
	req.Header.Set("User-Agent", gofileUA)
	resp, err := client.Do(req)
	if err != nil {
		return gofileNode{}, fmt.Errorf("consultar Gofile: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return gofileNode{}, fmt.Errorf("ler contents do Gofile: %w", err)
	}
	var data struct {
		Status string     `json:"status"`
		Data   gofileNode `json:"data"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return gofileNode{}, fmt.Errorf("ler contents do Gofile: %w", err)
	}
	return gofileNodeFromStatus(data.Status, data.Data)
}

// gofileNodeFromStatus traduz o campo status da API. Os textos são os que a
// interface já conhece; trocar uma letra faria o Capturador mostrar outra frase.
func gofileNodeFromStatus(status string, data gofileNode) (gofileNode, error) {
	switch status {
	case "ok":
		return data, nil
	case "error-rateLimit":
		return gofileNode{}, fmt.Errorf("RATE_LIMIT:120:Gofile limitou as requisições. Retry automático agendado.")
	case "error-notPremium":
		return gofileNode{}, fmt.Errorf("Gofile rejeitou a sessão de convidado (token do site expirado). Tente novamente mais tarde.")
	default:
		if status != "" {
			return gofileNode{}, fmt.Errorf("Gofile respondeu: %s", status)
		}
		return gofileNode{}, fmt.Errorf("Gofile: resposta inesperada da API")
	}
}

// gofileSessionRejected diz se vale a pena abrir outra sessão. O Rust olha
// "notPremium" e "expirado" no texto; a frase em português traz a segunda.
func gofileSessionRejected(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return strings.Contains(text, "notPremium") || strings.Contains(text, "expirado")
}

// gofileRead consulta o conteúdo e, se a sessão foi recusada, tenta uma vez
// com um token novo. custom não mexe no cache global.
func (p GofileProvider) gofileRead(ctx context.Context, client *http.Client, base, contentID string, custom bool) (gofileNode, string, error) {
	token, err := gofileSession(ctx, client, base, custom)
	if err != nil {
		return gofileNode{}, "", err
	}
	node, err := gofileContents(ctx, client, base, token, contentID, p.websiteToken(token))
	if err == nil || !gofileSessionRejected(err) {
		return node, token, err
	}
	if !custom {
		invalidateGofileToken()
	}
	token, err = gofileSession(ctx, client, base, custom)
	if err != nil {
		return gofileNode{}, "", err
	}
	node, err = gofileContents(ctx, client, base, token, contentID, p.websiteToken(token))
	return node, token, err
}
