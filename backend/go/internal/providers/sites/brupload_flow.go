package sites

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Este arquivo é o fluxo gratuito do BRUpload (brupload.go lê as páginas): download1, a contagem
// regressiva, o captcha e download2, que revela o link do arquivo.

// bruploadStep1 monta o formulário do passo download1 (o clique no botão grátis). Campos vazios
// ficam de fora, como o site espera.
func bruploadStep1(html, referer string) url.Values {
	id := bruploadFileCode(referer)
	login, _ := hiddenInput(html, "usr_login")
	name, ok := hiddenInput(html, "fname")
	if !ok || name == "" {
		name = bruploadPlaceholder
	}
	method, ok := hiddenInput(html, "method_free")
	if !ok || method == "" {
		method = "Download Gratuito >>"
	}
	form := url.Values{"op": {"download1"}, "id": {id}, "fname": {name}, "referer": {referer}, "method_free": {method}}
	if login != "" {
		form.Set("usr_login", login)
	}
	return form
}

// bruploadStep2 monta o formulário do passo download2 com os campos escondidos do passo anterior e,
// quando há, a resposta do captcha (serve para reCAPTCHA e hCaptcha).
func bruploadStep2(html, referer, token string) url.Values {
	form := url.Values{}
	for _, field := range hiddenInputs(html) {
		switch field.Name {
		case "op", "id", "rand", "referer", "method_free", "method_premium", "usr_login", "fname":
			form.Set(field.Name, field.Value)
		}
	}
	if form.Get("referer") == "" {
		form.Set("referer", referer)
	}
	if !form.Has("adblock_detected") {
		form.Set("adblock_detected", "0")
	}
	if token != "" {
		form.Set("g-recaptcha-response", token)
		form.Set("h-captcha-response", token)
	}
	return form
}

// bruploadVerdict lê a página de um passo à procura do erro do site (conta grátis com limite de
// tamanho vira PREMIUM_REQUIRED, definitivo) e do captcha pendente (só conta sem token).
func bruploadVerdict(html, page, token, blocked string) error {
	if text, ok := firstMatch(html, bruploadError); ok {
		if message := plainText(text); message != "" {
			lower := strings.ToLower(message)
			if strings.Contains(lower, "download files up to") && strings.Contains(lower, "only") {
				return errPremium("BRUpload", message)
			}
			return fmt.Errorf("BRUpload %s: %s", blocked, message)
		}
	}
	if token == "" {
		if sitekey, ok := firstMatch(html, bruploadRecaptcha); ok {
			return errCaptcha("recaptcha2", sitekey, page)
		}
		if sitekey, ok := firstMatch(html, bruploadHcaptcha); ok {
			return errCaptcha("hcaptcha", sitekey, page)
		}
	}
	return nil
}

// Resolve percorre o modo gratuito: download1, a contagem regressiva, download2 e o link do
// arquivo. O token do captcha resolvido vem no fragmento do link (#captcha_token=...). O motor
// baixa do endereço devolvido, com a sessão (cookies) do navegador de mentira.
func (p BruploadProvider) Resolve(ctx context.Context, base *http.Client, rawURL, apiBase string) (Resolved, error) {
	if bruploadFileCode(rawURL) == "" {
		return Resolved{}, fmt.Errorf("URL do BRUpload inválida")
	}
	token := captchaTokenFromURL(rawURL)
	page := bruploadPage(rawURL, apiBase)
	client := flowClient(base)
	initial, err := fetchPage(ctx, client, page, "")
	if err != nil {
		return Resolved{}, err
	}
	response, err := postForm(ctx, client, page, page, bruploadStep1(initial, page))
	if err != nil {
		return Resolved{}, err
	}
	if response.StatusCode >= 400 {
		response.Body.Close()
		return Resolved{}, fmt.Errorf("HTTP %d em %s", response.StatusCode, page)
	}
	step1 := pageText(response)
	if err := bruploadVerdict(step1, page, token, "bloqueou o download gratuito"); err != nil {
		return Resolved{}, err
	}
	if text, ok := firstMatch(step1, bruploadWait...); ok {
		seconds, _ := strconv.ParseUint(text, 10, 64)
		if err := sleepContext(ctx, time.Duration(min(seconds, bruploadMaxWait)+1)*time.Second); err != nil {
			return Resolved{}, err
		}
	}
	return bruploadFinish(ctx, client, page, step1, token)
}

// bruploadFinish envia o passo download2 e lê o link do arquivo na resposta: o endereço da página
// ("downloadbtn" ou um redirecionamento por script) ou o Location de um redirecionamento.
func bruploadFinish(ctx context.Context, base *http.Client, page, step1, token string) (Resolved, error) {
	response, err := postForm(ctx, noRedirect(base), page, page, bruploadStep2(step1, page, token))
	if err != nil {
		return Resolved{}, err
	}
	if target, ok := redirectTarget(response); ok {
		response.Body.Close()
		return Resolved{URL: target, Header: finalHeader(base, target, page)}, nil
	}
	if isFileResponse(response) {
		response.Body.Close()
		return Resolved{}, fmt.Errorf("O BRUpload entregou o arquivo direto na resposta do formulário, que o app ainda não sabe baixar")
	}
	if response.StatusCode >= 400 {
		response.Body.Close()
		return Resolved{}, fmt.Errorf("HTTP %d em %s", response.StatusCode, page)
	}
	step2 := pageText(response)
	if err := bruploadVerdict(step2, page, token, "rejeitou o download"); err != nil {
		return Resolved{}, err
	}
	direct, ok := firstMatch(step2, bruploadDirect...)
	if !ok {
		return Resolved{}, errPremium("BRUpload", "o host pode exigir premium, captcha adicional ou outro limite")
	}
	return Resolved{URL: direct, Header: finalHeader(base, direct, page)}, nil
}
