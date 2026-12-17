package providers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// Este arquivo é o cliente do helper de navegador do Electron para o Send.now: manda ações
// JSON na porta SENDNOW_PROXY_PORT e cai num POST no próprio site quando o helper não responde.

// sendNowElectronProxyPort lê a porta em que o servidor de helpers do Electron escuta;
// string vazia significa que o helper não está configurado.
func sendNowElectronProxyPort() string {
	return os.Getenv("SENDNOW_PROXY_PORT")
}

// sendNowHelperProxyToken lê o token compartilhado que o Electron exige em toda chamada ao
// helper, já sem espaços nas pontas.
func sendNowHelperProxyToken() string {
	return strings.TrimSpace(os.Getenv("GDOWNLOADER_HELPER_TOKEN"))
}

// browserAction envia uma ação JSON ao helper local do Electron (autenticada com o token)
// e decodifica a resposta; porta ou token ausentes e HTTP 400+ viram erro em português.
func (p SendNowProvider) browserAction(payload interface{}) (map[string]interface{}, error) {
	port := sendNowElectronProxyPort()
	token := sendNowHelperProxyToken()
	if port == "" || token == "" {
		return nil, fmt.Errorf("Helper local do Send.now não disponível")
	}
	body, _ := json.Marshal(payload)
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%s/", port), strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GDownloader-Token", token)
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Helper local do Send.now respondeu HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out map[string]interface{}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("Resposta inválida do helper local do Send.now: %v: %s", err, string(b))
	}
	return out, nil
}

// ResolveDirectURL tenta primeiro o helper do navegador (ação sendnow_resolve) e usa o link
// http(s) que ele devolver; se ele falhar ou não trouxer link, cai no POST op=download2 no
// site (sendNowFallbackResolve) e devolve o Location final.
func (p SendNowProvider) ResolveDirectURL(client *http.Client, id string) (string, error) {
	sourceURL := fmt.Sprintf("https://send.now/%s", id)
	result, browserErr := p.browserAction(map[string]interface{}{"action": "sendnow_resolve", "url": sourceURL})
	if browserErr == nil {
		if urlStr, ok := result["url"].(string); ok && (strings.HasPrefix(urlStr, "http://") || strings.HasPrefix(urlStr, "https://")) {
			return urlStr, nil
		}
	}
	return sendNowFallbackResolve(result, sourceURL, id, browserErr)
}

// sendNowFallbackResolve monta o POST op=download2 com o que o helper informou (id, rand,
// referer, User-Agent e cookie), não segue redirect e lê o Location; sem Location devolve erro
// citando o erro do helper, quando houver.
func sendNowFallbackResolve(result map[string]interface{}, sourceURL, id string, browserErr error) (string, error) {
	resolver := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	downloadID := sendNowResolveDownloadID(result, id)
	randVal := ""
	referer := sourceURL
	if result != nil {
		if v, ok := result["rand"].(string); ok {
			randVal = v
		}
		if v, ok := result["referer"].(string); ok && strings.HasPrefix(v, "https://send.now/") {
			referer = v
		}
	}
	form := fmt.Sprintf("op=download2&id=%s&rand=%s&referer=%s&method_free=&method_premium=", downloadID, randVal, referer)
	form = strings.ReplaceAll(form, " ", "%20")
	req, _ := http.NewRequest("POST", sendNowHome, strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", sendNowHome)
	sendNowApplyHelperHeaders(req, result)
	resp, err := resolver.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	loc := resp.Header.Get("Location")
	if loc != "" && (strings.HasPrefix(loc, "http://") || strings.HasPrefix(loc, "https://")) {
		return loc, nil
	}
	detail := ""
	if browserErr != nil {
		detail = fmt.Sprintf(" (%v)", browserErr)
	}
	return "", fmt.Errorf("Send.now não retornou o link temporário do arquivo%s", detail)
}

// sendNowResolveDownloadID usa o downloadId do helper quando ele é alfanumérico; caso
// contrário mantém o id original da URL.
func sendNowResolveDownloadID(result map[string]interface{}, id string) string {
	if result == nil {
		return id
	}
	v, ok := result["downloadId"].(string)
	if !ok || v == "" || !isAlphanumeric(v) {
		return id
	}
	return v
}

// sendNowApplyHelperHeaders copia User-Agent e Cookie devolvidos pelo helper para a
// requisição, quando existirem.
func sendNowApplyHelperHeaders(req *http.Request, result map[string]interface{}) {
	if result == nil {
		return
	}
	if ua, ok := result["userAgent"].(string); ok && strings.TrimSpace(ua) != "" {
		req.Header.Set("User-Agent", ua)
	}
	if cookie, ok := result["cookieHeader"].(string); ok && strings.TrimSpace(cookie) != "" {
		req.Header.Set("Cookie", cookie)
	}
}
