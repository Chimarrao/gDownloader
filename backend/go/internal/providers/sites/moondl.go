package sites

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gdownloader-go/internal/models"
)

// MoonDLProvider baixa do MoonDL (moondl.com/<código>), um site no estilo XFileSharing: a página
// do arquivo tem um formulário (op=download1), depois uma contagem regressiva e um captcha
// (op=download2) que termina num redirecionamento para o arquivo.
type MoonDLProvider struct{}

// Padrões de leitura da página (compilados uma vez).
var (
	moondlTitle      = regexp.MustCompile(`(?is)<title>\s*Download\s+(.+?)\s*-\s*MoonDL\s*</title>`)
	moondlSizeLabel  = regexp.MustCompile(`(?is)File size[^0-9]{0,40}([0-9]+(?:[.,][0-9]+)?\s*(?:KB|MB|GB|TB))`)
	moondlSizeParens = regexp.MustCompile(`(?is)\(([0-9]+(?:[.,][0-9]+)?\s*(?:KB|MB|GB|TB))\)`)
	moondlErrorBox   = regexp.MustCompile(`(?is)<div class="err">\s*(.*?)\s*</div>`)
	moondlSitekey    = regexp.MustCompile(`g-recaptcha[^>]+data-sitekey=["']([^"']+)["']`)
	moondlWaitClass  = regexp.MustCompile(`class=["']seconds["'][^>]*>\s*(\d+)\s*<`)
	moondlWaitVars   = []*regexp.Regexp{
		regexp.MustCompile(`var\s+countdown\s*=\s*(\d+)`),
		regexp.MustCompile(`var\s+seconds\s*=\s*(\d+)`),
		regexp.MustCompile(`estimated_time\s*=\s*(\d+)`),
	}
	moondlDirectLink = []*regexp.Regexp{
		regexp.MustCompile(`(?is)href=["'](https?://[^"']+)["'][^>]*id=["']downloadbtn`),
		regexp.MustCompile(`(?is)href=["'](https?://[^"']+)["'][^>]*class=["'][^"']*downloadbtn`),
		regexp.MustCompile(`(?is)window\.location\s*=\s*["'](https?://[^"']+)["']`),
		regexp.MustCompile(`(?is)document\.location\s*=\s*["'](https?://[^"']+)["']`),
	}
)

// moondlMaxWait é a maior contagem que vale esperar dentro do download; acima disso o motor
// reagenda a tentativa (RATE_LIMIT) em vez de ficar parado.
const moondlMaxWait = 300

// Matches aceita moondl.com/<código> (8 ou mais letras e números).
func (p MoonDLProvider) Matches(rawURL string) bool {
	return p.FileCode(rawURL) != ""
}

// FileCode é o código do arquivo no link, ou "" se o link não tem um.
func (p MoonDLProvider) FileCode(rawURL string) string {
	if !HostMatches(rawURL, []string{"moondl.com", "www.moondl.com"}) {
		return ""
	}
	segments := PathSegments(rawURL)
	if len(segments) == 0 || len(segments[0]) < 8 {
		return ""
	}
	for _, ch := range segments[0] {
		if (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') && (ch < '0' || ch > '9') {
			return ""
		}
	}
	return segments[0]
}

// FileInfo lê a página do arquivo: nome e tamanho. Arquivo apagado é falha definitiva.
func (p MoonDLProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	if client == nil {
		client = flowClient(true)
	}
	html, err := getPage(ctx, client, rebase(strings.SplitN(rawURL, "#", 2)[0], baseURL(apiBase, "GDL_MOONDL_API", "")), "")
	if err != nil {
		return models.FileInfo{}, err
	}
	if moondlRemoved(html) {
		return models.FileInfo{}, errRemoved("MoonDL")
	}
	return models.FileInfo{Filename: safeDiskName(moondlFilename(html), "arquivo_moondl"), Size: moondlSize(html)}, nil
}

// moondlRemoved reconhece a página de arquivo apagado.
func moondlRemoved(html string) bool {
	lower := strings.ToLower(html)
	return strings.Contains(lower, "file was deleted") || strings.Contains(lower, "file not found") || strings.Contains(lower, "404 not found")
}

// moondlFilename lê o nome do arquivo: o campo fname do formulário, ou o título da página.
func moondlFilename(html string) string {
	if name, ok := hiddenInput(html, "fname"); ok && name != "" {
		return name
	}
	if title, ok := firstMatch(html, moondlTitle); ok {
		return decodeEntities(title)
	}
	return ""
}

// moondlSize lê o tamanho ("File size: 1.2 GB" ou "(1.2 GB)"); zero se não achar.
func moondlSize(html string) uint64 {
	for _, pattern := range []*regexp.Regexp{moondlSizeLabel, moondlSizeParens} {
		if text, ok := firstMatch(html, pattern); ok {
			if size := ParseHumanSize(decodeEntities(text)); size > 0 {
				return size
			}
		}
	}
	return 0
}

// moondlError lê a mensagem da caixa de erro da página, sem marcas HTML.
func moondlError(html string) string {
	if raw, ok := firstMatch(html, moondlErrorBox); ok {
		return plainText(raw)
	}
	return ""
}

// moondlPremium reconhece o erro de quem só a conta paga baixa (arquivo grande, upgrade).
func moondlPremium(message string) bool {
	lower := strings.ToLower(message)
	for _, marker := range []string{"upgrade your account", "premium", "1000 mb only"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// moondlWait lê a contagem regressiva da página, em segundos (0 e false se não há).
func moondlWait(html string) (uint64, bool) {
	if text, ok := firstMatch(html, append([]*regexp.Regexp{moondlWaitClass}, moondlWaitVars...)...); ok {
		seconds, _ := strconv.ParseUint(text, 10, 64)
		return seconds, true
	}
	if strings.Contains(html, "countdown('#countdown .seconds')") {
		return 60, true
	}
	return 0, false
}

// Resolve percorre as duas etapas do formulário e devolve o endereço final do arquivo, com os
// cookies da sessão. O motor chama isto a cada tentativa. Devolve RATE_LIMIT (contagem longa ou
// limite do modo gratuito), PREMIUM_REQUIRED, REMOVED ou CAPTCHA_REQUIRED conforme a página; o
// token do captcha resolvido vem no fragmento do link (#captcha_token=...).
func (p MoonDLProvider) Resolve(ctx context.Context, rawURL, apiBase string) (Resolved, error) {
	code := p.FileCode(rawURL)
	if code == "" {
		return Resolved{}, fmt.Errorf("URL do MoonDL inválida")
	}
	page := rebase(strings.SplitN(rawURL, "#", 2)[0], baseURL(apiBase, "GDL_MOONDL_API", ""))
	token := captchaTokenFromURL(rawURL)
	client := flowClient(true)
	initial, err := getPage(ctx, client, page, "")
	if err != nil {
		return Resolved{}, err
	}
	if moondlRemoved(initial) {
		return Resolved{}, errRemoved("MoonDL")
	}
	step1, err := p.download1(ctx, client, page, code, initial)
	if err != nil {
		return Resolved{}, err
	}
	if err := moondlStep1Verdict(ctx, step1, page, token); err != nil {
		return Resolved{}, err
	}
	return p.download2(ctx, page, step1, token, client)
}

// download1 envia o primeiro formulário (escolha do modo gratuito) e devolve a página seguinte.
func (p MoonDLProvider) download1(ctx context.Context, client *http.Client, page, code, html string) (string, error) {
	form := url.Values{"op": {"download1"}, "id": {code}, "referer": {page}, "method_free": {"1"}}
	if login, ok := hiddenInput(html, "usr_login"); ok && login != "" {
		form.Set("usr_login", login)
	}
	name, ok := hiddenInput(html, "fname")
	if !ok || name == "" {
		name = "arquivo_moondl"
	}
	form.Set("fname", name)
	response, err := postForm(ctx, client, page, page, form)
	if err != nil {
		return "", err
	}
	if response.StatusCode >= 400 {
		response.Body.Close()
		return "", fmt.Errorf("MoonDL HTTP %d", response.StatusCode)
	}
	return pageText(response), nil
}

// moondlStep1Verdict lê a página do primeiro passo: erro de conta paga ou de limite, contagem
// regressiva (espera) e captcha pendente.
func moondlStep1Verdict(ctx context.Context, html, page, token string) error {
	if message := moondlError(html); message != "" {
		lower := strings.ToLower(message)
		if moondlPremium(message) {
			return errPremium("MoonDL", message)
		}
		if strings.Contains(lower, "wait") || strings.Contains(lower, "limit") {
			return errRateLimit(3600, message)
		}
	}
	if wait, ok := moondlWait(html); ok {
		if wait > moondlMaxWait {
			return errRateLimit(wait, "MoonDL ainda está contando o tempo do modo gratuito")
		}
		if err := sleepContext(ctx, time.Duration(wait+1)*time.Second); err != nil {
			return err
		}
	}
	if sitekey, ok := firstMatch(html, moondlSitekey); ok && token == "" {
		return errCaptcha("recaptcha2", sitekey, page)
	}
	return nil
}

// download2 envia o segundo formulário (com o token do captcha) e lê o redirecionamento para o arquivo.
func (p MoonDLProvider) download2(ctx context.Context, page, html, token string, client *http.Client) (Resolved, error) {
	form := url.Values{}
	for _, field := range hiddenInputs(html) {
		switch field.Name {
		case "op", "id", "rand", "referer", "method_free", "method_premium", "usr_login", "fname":
			form.Set(field.Name, field.Value)
		}
	}
	if form.Get("referer") == "" {
		form.Set("referer", page)
	}
	if token != "" {
		form.Set("g-recaptcha-response", token)
		form.Set("h-captcha-response", token)
	}
	noFollow := *client
	noFollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := postForm(ctx, &noFollow, page, page, form)
	if err != nil {
		return Resolved{}, err
	}
	if target, ok := redirectTarget(response); ok {
		response.Body.Close()
		return Resolved{URL: target, Header: finalHeader(client, target, page)}, nil
	}
	if response.StatusCode >= 400 {
		response.Body.Close()
		return Resolved{}, fmt.Errorf("MoonDL HTTP %d", response.StatusCode)
	}
	return moondlStep2Page(pageText(response), page, client)
}

// moondlStep2Page lê a página que o segundo formulário devolveu em vez do redirecionamento: erro,
// espera, captcha ou o link direto do arquivo.
func moondlStep2Page(html, page string, client *http.Client) (Resolved, error) {
	if message := moondlError(html); message != "" && moondlPremium(message) {
		return Resolved{}, errPremium("MoonDL", message)
	}
	if wait, ok := moondlWait(html); ok {
		return Resolved{}, errRateLimit(wait, "MoonDL ainda não liberou o download gratuito")
	}
	if sitekey, ok := firstMatch(html, moondlSitekey); ok {
		return Resolved{}, errCaptcha("recaptcha2", sitekey, page)
	}
	if direct, ok := firstMatch(html, moondlDirectLink...); ok {
		return Resolved{URL: direct, Header: finalHeader(client, direct, page)}, nil
	}
	return Resolved{}, fmt.Errorf("MoonDL não expôs um link final de download")
}
