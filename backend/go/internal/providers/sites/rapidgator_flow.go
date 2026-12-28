package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Este arquivo é o fluxo gratuito do Rapidgator (rapidgator.go lê as páginas): o temporizador, o link
// final e o captcha.

// Resolve percorre o fluxo gratuito e devolve o endereço final do arquivo com a sessão. O motor
// chama isto a cada tentativa. O token do captcha resolvido vem no fragmento do link.
func (p RapidgatorProvider) Resolve(ctx context.Context, base *http.Client, rawURL, apiBase string) (Resolved, error) {
	token := captchaTokenFromURL(rawURL)
	client := flowClient(base)
	page, html, err := rapidgatorPage(ctx, client, rawURL, apiBase)
	if err != nil {
		return Resolved{}, err
	}
	if err := rapidgatorVerdict(html, page, token); err != nil {
		return Resolved{}, err
	}
	site := baseURL(apiBase, "GDL_RAPIDGATOR_API", rapidgatorDefaultBase)
	size := rapidgatorSizeOf(html)
	timerURL, captchaPage := jsString(html, "startTimerUrl"), jsString(html, "captchaUrl")
	if timerURL == "" {
		return p.withoutTimer(html, size, page, client)
	}
	fid, ok := firstMatch(html, rapidgatorFid)
	if !ok {
		return Resolved{}, fmt.Errorf("Rapidgator não expôs o identificador interno deste arquivo")
	}
	sid, err := rapidgatorStartTimer(ctx, client, site, timerURL, fid, page, jsNumber(html, "secs"))
	if err != nil {
		return Resolved{}, err
	}
	getURL := jsString(html, "getDownloadUrl")
	if getURL == "" {
		getURL = "/download/AjaxGetDownloadLink"
	}
	direct, err := rapidgatorLink(ctx, client, site, getURL, sid, captchaPage, page, token)
	if err != nil {
		return Resolved{}, err
	}
	return Resolved{URL: direct, Header: finalHeader(client, direct, page)}, nil
}

// withoutTimer trata a página sem temporizador: arquivo grande demais para o modo gratuito, ou o
// link pronto já na página.
func (p RapidgatorProvider) withoutTimer(html string, size uint64, page string, client *http.Client) (Resolved, error) {
	if size > 1<<30 && strings.Contains(strings.ToLower(html), "download files up to 1 gb in free mode") {
		return Resolved{}, errPremium("Rapidgator", "sem cota grátis para arquivos acima de 1 GB — precisa de conta premium")
	}
	if direct, ok := firstMatch(html, rapidgatorReady, rapidgatorButton); ok {
		return Resolved{URL: direct, Header: finalHeader(client, direct, page)}, nil
	}
	return Resolved{}, fmt.Errorf("Rapidgator não liberou um fluxo gratuito para este arquivo. O host pode exigir premium, captcha adicional ou outro espelho.")
}

// rapidgatorAJAX faz um GET AJAX e lê a resposta como JSON.
func rapidgatorAJAX(ctx context.Context, client *http.Client, endpoint, referer string) (map[string]any, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	setBrowserHeaders(request, referer)
	request.Header.Set("X-Requested-With", "XMLHttpRequest")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(pageText(response)), &data); err != nil {
		return nil, fmt.Errorf("resposta inesperada do Rapidgator")
	}
	return data, nil
}

// rapidgatorStartTimer inicia o temporizador, espera o tempo pedido e devolve o SID da sessão de download.
func rapidgatorStartTimer(ctx context.Context, client *http.Client, base, timerURL, fid, referer string, pageWait uint64) (string, error) {
	data, err := rapidgatorAJAX(ctx, client, rapidgatorAbsolute(base, timerURL)+"?fid="+url.QueryEscape(fid), referer)
	if err != nil {
		return "", err
	}
	if delay, _ := data["delay"].(float64); delay > 0 {
		return "", errRateLimit(uint64(delay), fmt.Sprintf("Rapidgator: aguarde %ds", int64(delay)))
	}
	if data["state"] == "error" {
		return "", fmt.Errorf("Rapidgator recusou o início do download: %v", orDefault(data["code"], "erro desconhecido"))
	}
	wait := pageWait
	for _, key := range []string{"delay", "wait", "secs"} { // o último que existir vence: secs, depois wait, depois delay
		if value, ok := data[key].(float64); ok {
			wait = uint64(value)
		}
	}
	if wait > rapidgatorMaxWait {
		return "", errRateLimit(wait, fmt.Sprintf("Rapidgator: aguarde %ds", wait))
	}
	if wait > 0 {
		if err := sleepContext(ctx, time.Duration(wait)*time.Second); err != nil {
			return "", err
		}
	}
	sid, _ := data["sid"].(string)
	if sid == "" {
		return "", errPremium("Rapidgator", "o host não retornou SID de download no modo gratuito")
	}
	return sid, nil
}

// orDefault devolve o valor, ou o padrão quando ele é nulo.
func orDefault(value any, fallback string) any {
	if value == nil {
		return fallback
	}
	return value
}

// rapidgatorLink pede o link final com o SID. Se o host pede captcha, passa pela página de captcha.
func rapidgatorLink(ctx context.Context, client *http.Client, base, getURL, sid, captchaPage, referer, token string) (string, error) {
	data, err := rapidgatorAJAX(ctx, client, rapidgatorAbsolute(base, getURL)+"?sid="+url.QueryEscape(sid), referer)
	if err != nil {
		return "", err
	}
	if data["state"] == "error" {
		code := fmt.Sprint(orDefault(data["code"], "erro desconhecido"))
		if strings.Contains(strings.ToLower(code), "captcha") && captchaPage != "" {
			if direct, err := rapidgatorCaptcha(ctx, client, rapidgatorAbsolute(base, captchaPage), referer, token); err != nil || direct != "" {
				return direct, err
			}
		}
		return "", errPremium("Rapidgator", fmt.Sprintf("o host não liberou o link final (%s)", code))
	}
	direct, _ := data["download_link"].(string)
	if direct == "" {
		direct, _ = data["url"].(string)
	}
	if direct == "" && captchaPage != "" {
		direct = rapidgatorAbsolute(base, captchaPage)
	}
	if direct == "" {
		return "", errPremium("Rapidgator", "o host não retornou URL de download")
	}
	if strings.Contains(direct, "/download/captcha") {
		resolved, err := rapidgatorCaptcha(ctx, client, direct, referer, token)
		if err != nil {
			return "", err
		}
		if resolved == "" {
			return "", errPremium("Rapidgator", "o host ainda não liberou o link após o captcha")
		}
		return resolved, nil
	}
	return direct, nil
}

// rapidgatorAbsolute completa um caminho do site com o servidor.
func rapidgatorAbsolute(base, pathOrURL string) string {
	if strings.HasPrefix(pathOrURL, "http://") || strings.HasPrefix(pathOrURL, "https://") {
		return pathOrURL
	}
	return base + pathOrURL
}

// rapidgatorCaptcha trata a página de captcha: com token, envia a resposta e o redirecionamento (ou o
// link da página) é o endereço final; sem token (ou sem liberar), lê a página e pede o captcha.
func rapidgatorCaptcha(ctx context.Context, client *http.Client, captchaPage, referer, token string) (string, error) {
	if token != "" {
		form := url.Values{"g-recaptcha-response": {token}, "h-captcha-response": {token}, "captcha_token": {token}}
		response, err := postForm(ctx, client, captchaPage, referer, form)
		if err != nil {
			return "", err
		}
		finalURL := response.Request.URL.String()
		if !strings.Contains(finalURL, "/download/captcha") {
			response.Body.Close()
			return finalURL, nil
		}
		if direct, ok := firstMatch(pageText(response), rapidgatorReady, rapidgatorButton); ok {
			return direct, nil
		}
	}
	html, err := fetchPage(ctx, client, captchaPage, referer)
	if err != nil {
		return "", err
	}
	if sitekey, ok := firstMatch(html, rapidgatorRecaptcha); ok {
		return "", errCaptcha("recaptcha2", sitekey, captchaPage)
	}
	if sitekey, ok := firstMatch(html, rapidgatorHcaptcha); ok {
		return "", errCaptcha("hcaptcha", sitekey, captchaPage)
	}
	direct, _ := firstMatch(html, rapidgatorReady, rapidgatorButton)
	return direct, nil
}
