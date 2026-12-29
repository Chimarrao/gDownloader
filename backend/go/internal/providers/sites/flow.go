package sites

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Este arquivo reúne o que os sites de "página + formulário" (MoonDL, BRFiles, 1Fichier...) têm em
// comum: cliente com cookies, leitura da página e dos campos do formulário, espera de contagem
// regressiva e os erros que o motor entende (RATE_LIMIT, CAPTCHA_REQUIRED, PREMIUM_REQUIRED...).

// Resolved é o endereço final de um arquivo, descoberto na hora de baixar, com o que o servidor
// exige junto (Referer, cookies da sessão e User-Agent). O motor baixa desse endereço.
type Resolved struct {
	URL    string
	Header http.Header
}

// maxPageBytes limita a leitura de uma página HTML.
const maxPageBytes = 2 << 20

// flowClient é o navegador de mentira de um fluxo: guarda os cookies entre as chamadas e herda a
// conexão do cliente do motor (base): é por ela que passam o Tor e o proxy que o usuário escolheu.
// base nil usa a conexão padrão (consultas feitas na hora de adicionar o link).
func flowClient(base *http.Client) *http.Client {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 60 * time.Second}
	if base != nil {
		client.Transport = base.Transport
	}
	return client
}

// noRedirect devolve uma cópia do cliente que não segue redirecionamentos: o Location da resposta é
// o endereço final do arquivo.
func noRedirect(client *http.Client) *http.Client {
	copied := *client
	copied.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &copied
}

// pageText lê o corpo de uma resposta como texto (até maxPageBytes).
func pageText(response *http.Response) string {
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, maxPageBytes))
	return string(body)
}

// fetchPage busca uma página. Status de erro (4xx/5xx) vira erro.
func fetchPage(ctx context.Context, client *http.Client, pageURL, referer string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", err
	}
	setBrowserHeaders(request, referer)
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	if response.StatusCode >= 400 {
		response.Body.Close()
		return "", fmt.Errorf("HTTP %d em %s", response.StatusCode, pageURL)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxPageBytes))
	if err != nil {
		// A conexão caiu no meio da página (visto no 1Fichier: a primeira resposta vinha cortada). Sem
		// este erro o app trabalhava com meia página e dava nome e tamanho errados; com ele o motor
		// trata como queda de rede e tenta de novo.
		return "", fmt.Errorf("página cortada no meio (%s): %w", pageURL, err)
	}
	return string(body), nil
}

// postForm envia um formulário e devolve a resposta sem ler o corpo (quem chama decide: seguir o
// redirecionamento, ler o HTML ou descartar).
func postForm(ctx context.Context, client *http.Client, pageURL, referer string, form url.Values) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, pageURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	setBrowserHeaders(request, referer)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return client.Do(request)
}

// setBrowserHeaders põe o User-Agent e o Referer de um navegador. Sem Accept-Language de propósito:
// os sites devolvem a página no idioma padrão (inglês), que é o dos textos que os provedores leem
// (um "Download file X" que vira "Descarregar ficheiro X" quebraria a leitura do nome).
func setBrowserHeaders(request *http.Request, referer string) {
	request.Header.Set("User-Agent", DefaultUserAgent)
	if referer != "" {
		request.Header.Set("Referer", referer)
	}
}

// finalHeader são os cabeçalhos para baixar o endereço final: o mesmo navegador (cookies da sessão,
// User-Agent) e o Referer da página.
func finalHeader(client *http.Client, finalURL, referer string) http.Header {
	header := http.Header{}
	header.Set("User-Agent", DefaultUserAgent)
	if referer != "" {
		header.Set("Referer", referer)
	}
	if parsed, err := url.Parse(finalURL); err == nil && client.Jar != nil {
		var pairs []string
		for _, cookie := range client.Jar.Cookies(parsed) {
			pairs = append(pairs, cookie.Name+"="+cookie.Value)
		}
		if len(pairs) > 0 {
			header.Set("Cookie", strings.Join(pairs, "; "))
		}
	}
	return header
}

// redirectTarget devolve o endereço de um redirecionamento (Location resolvido contra a página).
func redirectTarget(response *http.Response) (string, bool) {
	if response.StatusCode < 300 || response.StatusCode >= 400 {
		return "", false
	}
	location, err := response.Location()
	if err != nil {
		return "", false
	}
	return location.String(), true
}

// sleepContext espera `wait`, ou volta antes se o contexto for cancelado (pausa do download).
func sleepContext(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Erros que o motor entende pelo prefixo (ver engine/retry.go).

// errRemoved é o arquivo que não existe mais (falha definitiva).
func errRemoved(provider string) error {
	return fmt.Errorf("REMOVED:%s:Arquivo não localizado no %s", provider, provider)
}

// errPremium é o que só a conta paga baixa (falha definitiva).
func errPremium(provider, detail string) error {
	return fmt.Errorf("PREMIUM_REQUIRED:%s:%s", provider, detail)
}

// errRateLimit é a espera que o site impôs: o motor tenta de novo depois de `secs`.
func errRateLimit(secs uint64, message string) error {
	return fmt.Errorf("RATE_LIMIT:%d:%s", secs, message)
}

// errCaptcha pede ao usuário (ou ao solver) um captcha para esta página.
func errCaptcha(kind, sitekey, pageURL string) error {
	return fmt.Errorf("CAPTCHA_REQUIRED:%s:%s:%s", kind, sitekey, pageURL)
}

// Leitura de HTML sem biblioteca: os sites mudam pouco e os padrões são pequenos.

var (
	hiddenInputPattern = regexp.MustCompile(`(?is)<input[^>]*name=["']([^"']+)["'][^>]*value=["']([^"']*)["'][^>]*>`)
	tagPattern         = regexp.MustCompile(`(?is)<[^>]+>`)
	breakPattern       = regexp.MustCompile(`(?is)<br\s*/?>`)
)

// decodeEntities troca as entidades HTML mais comuns pelo caractere.
func decodeEntities(value string) string {
	replacer := strings.NewReplacer("&gt;", ">", "&lt;", "<", "&amp;", "&", "&quot;", "\"", "&#039;", "'", "&#133;", "...")
	return strings.TrimSpace(replacer.Replace(value))
}

// plainText tira as marcas HTML (quebra de linha vira espaço) e decodifica o texto.
func plainText(value string) string {
	withoutBreaks := breakPattern.ReplaceAllString(value, " ")
	return decodeEntities(strings.ReplaceAll(tagPattern.ReplaceAllString(withoutBreaks, " "), "\n", " "))
}

// formField é um campo <input name=... value=...> do formulário, na ordem em que aparece.
type formField struct{ Name, Value string }

// hiddenInputs lê os campos name/value da página, já decodificados.
func hiddenInputs(html string) []formField {
	var fields []formField
	for _, match := range hiddenInputPattern.FindAllStringSubmatch(html, -1) {
		fields = append(fields, formField{Name: strings.TrimSpace(match[1]), Value: decodeEntities(strings.TrimSpace(match[2]))})
	}
	return fields
}

// hiddenInput lê o valor de um campo pelo nome (e se ele existe).
func hiddenInput(html, name string) (string, bool) {
	for _, field := range hiddenInputs(html) {
		if field.Name == name {
			return field.Value, true
		}
	}
	return "", false
}

// firstMatch devolve o primeiro grupo do primeiro padrão que casar com o HTML.
func firstMatch(html string, patterns ...*regexp.Regexp) (string, bool) {
	for _, pattern := range patterns {
		if match := pattern.FindStringSubmatch(html); len(match) > 1 {
			return match[1], true
		}
	}
	return "", false
}

// captchaTokenFromURL lê o token de captcha que o motor põe no fragmento do link (#captcha_token=...).
func captchaTokenFromURL(rawURL string) string {
	_, fragment, _ := strings.Cut(rawURL, "#")
	for _, part := range strings.Split(fragment, "&") {
		if value, ok := strings.CutPrefix(part, "captcha_token="); ok {
			return value
		}
	}
	return ""
}

// rebase troca o servidor de um link pelo override (teste ou e2e). Sem override, devolve o link.
func rebase(rawURL, base string) string {
	if base == "" {
		return rawURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	parsed.Fragment = ""
	return base + parsed.RequestURI()
}
