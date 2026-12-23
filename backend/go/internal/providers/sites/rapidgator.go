package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gdownloader-go/internal/models"
)

// RapidgatorProvider baixa do Rapidgator (rapidgator.net/file/<id>) no modo gratuito: a página
// entrega um identificador, um temporizador (AJAX), um segundo AJAX com o link e, às vezes, uma
// página de captcha. Arquivo acima de 1 GB só a conta paga baixa.
type RapidgatorProvider struct{}

const rapidgatorDefaultBase = "https://rapidgator.net"

// Padrões de leitura das páginas.
var (
	rapidgatorFileID    = regexp.MustCompile(`rapidgator\.net/file/([a-f0-9]+)`)
	rapidgatorSize      = regexp.MustCompile(`(?i)([0-9]+(?:[.,][0-9]+)?)\s*(KB|MB|GB|TB)`)
	rapidgatorFid       = regexp.MustCompile(`var\s+fid\s*=\s*(\d+)`)
	rapidgatorReady     = regexp.MustCompile(`download_link\s*=\s*'([^']+)'`)
	rapidgatorButton    = regexp.MustCompile(`href=["'](https?://[^"']+)["'][^>]*class=["'][^"']*btn-download`)
	rapidgatorRecaptcha = regexp.MustCompile(`g-recaptcha[^>]+data-sitekey=["']([^"']+)["']`)
	rapidgatorHcaptcha  = regexp.MustCompile(`h-captcha[^>]+data-sitekey=["']([^"']+)["']`)
	rapidgatorDelayJSON = regexp.MustCompile(`"delay":\s*(\d+)`)
	rapidgatorH1        = regexp.MustCompile(`(?is)<h1[^>]*>(.*?)</h1>`)
	rapidgatorTitle     = regexp.MustCompile(`(?is)<title>(.*?)</title>`)
)

// rapidgatorMaxWait é a maior espera que vale ficar parado dentro do download; acima disso o
// motor reagenda a tentativa.
const rapidgatorMaxWait = 180

// Matches aceita rapidgator.net/file/<id>.
func (p RapidgatorProvider) Matches(rawURL string) bool {
	if !HostMatches(rawURL, []string{"rapidgator.net", "www.rapidgator.net"}) {
		return false
	}
	segments := PathSegments(rawURL)
	return len(segments) >= 2 && segments[0] == "file"
}

// rapidgatorPage lê a página do arquivo (sem o fragmento do link) e devolve o endereço limpo dela.
func rapidgatorPage(ctx context.Context, client *http.Client, rawURL, apiBase string) (string, string, error) {
	clean := strings.SplitN(rawURL, "#", 2)[0]
	if !rapidgatorFileID.MatchString(clean) {
		return "", "", fmt.Errorf("URL do Rapidgator inválida")
	}
	clean = rebase(clean, baseURL(apiBase, "GDL_RAPIDGATOR_API", ""))
	html, err := getPage(ctx, client, clean, "")
	return clean, html, err
}

// FileInfo lê a página: nome e tamanho. Arquivo apagado, espera por IP e captcha viram os erros
// que o motor entende (como no Rust, a página já pode pedir captcha ou espera).
func (p RapidgatorProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	if client == nil {
		client = flowClient(true)
	}
	clean, html, err := rapidgatorPage(ctx, client, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	if err := rapidgatorVerdict(html, clean, ""); err != nil {
		return models.FileInfo{}, err
	}
	return models.FileInfo{Filename: safeDiskName(rapidgatorName(html), "arquivo_rapidgator"), Size: rapidgatorSizeOf(html)}, nil
}

// rapidgatorVerdict lê a página à procura de arquivo apagado, espera por IP e captcha pendente
// (o captcha só conta se o token ainda não foi resolvido).
func rapidgatorVerdict(html, page, token string) error {
	lower := strings.ToLower(html)
	for _, marker := range []string{"file not found", "file was removed", "download file not found", "error 404"} {
		if strings.Contains(lower, marker) {
			return errRemoved("Rapidgator")
		}
	}
	if secs := rapidgatorWait(html); secs > 0 {
		return errRateLimit(secs, fmt.Sprintf("Rapidgator: aguarde %d hora(s)", secs/3600))
	}
	if token == "" {
		if sitekey, ok := firstMatch(html, rapidgatorRecaptcha); ok {
			return errCaptcha("recaptcha2", sitekey, page)
		}
		if sitekey, ok := firstMatch(html, rapidgatorHcaptcha); ok {
			return errCaptcha("hcaptcha", sitekey, page)
		}
	}
	return nil
}

// rapidgatorWait lê a espera pedida pela página ("please wait 2 hours", "try again in 30 minutes",
// ou "delay":3600 num JSON). Zero se não há.
func rapidgatorWait(html string) uint64 {
	lower := strings.ToLower(html)
	for _, phrase := range []string{"please wait ", "try again in ", "wait "} {
		position := strings.Index(lower, phrase)
		if position < 0 {
			continue
		}
		rest := lower[position+len(phrase):]
		digits := rest[:len(rest)-len(strings.TrimLeft(rest, "0123456789"))]
		count, err := strconv.ParseUint(digits, 10, 64)
		if err != nil {
			continue
		}
		after := strings.TrimLeft(rest[len(digits):], " \t\r\n")
		switch {
		case strings.HasPrefix(after, "hour"):
			return count * 3600
		case strings.HasPrefix(after, "minute"):
			return count * 60
		case strings.HasPrefix(after, "second"):
			return count
		}
	}
	if text, ok := firstMatch(html, rapidgatorDelayJSON); ok {
		delay, _ := strconv.ParseUint(text, 10, 64)
		return delay
	}
	return 0
}

// rapidgatorName lê o nome do arquivo: o título ("Download file nome.ext") ou o <h1>.
func rapidgatorName(html string) string {
	if title, ok := firstMatch(html, rapidgatorTitle); ok {
		cleaned := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(title), "Download file "), "Download "))
		if cleaned != "" && !strings.Contains(strings.ToLower(cleaned), "rapidgator") {
			return cleaned
		}
	}
	if heading, ok := firstMatch(html, rapidgatorH1); ok {
		if name := strings.TrimSpace(heading); name != "" && !strings.Contains(strings.ToLower(name), "rapidgator") {
			return name
		}
	}
	return ""
}

// rapidgatorSizeOf lê o tamanho: logo depois de "File size:", ou o primeiro número com unidade da página.
func rapidgatorSizeOf(html string) uint64 {
	lower := strings.ToLower(html)
	if position := strings.Index(lower, "file size:"); position >= 0 {
		slice := html[position:min(len(html), position+300)]
		if match := rapidgatorSize.FindStringSubmatch(slice); match != nil {
			return ParseHumanSize(match[1] + " " + match[2])
		}
	}
	if match := rapidgatorSize.FindStringSubmatch(html); match != nil {
		return ParseHumanSize(match[1] + " " + match[2])
	}
	return 0
}

// jsString lê "var nome = 'valor'" da página.
func jsString(html, name string) string {
	match := regexp.MustCompile(`var\s+` + regexp.QuoteMeta(name) + `\s*=\s*'([^']*)'`).FindStringSubmatch(html)
	if match == nil {
		return ""
	}
	return match[1]
}

// jsNumber lê "var nome = 123" da página.
func jsNumber(html, name string) uint64 {
	match := regexp.MustCompile(`var\s+` + regexp.QuoteMeta(name) + `\s*=\s*(\d+)`).FindStringSubmatch(html)
	if match == nil {
		return 0
	}
	value, _ := strconv.ParseUint(match[1], 10, 64)
	return value
}

// Resolve percorre o fluxo gratuito e devolve o endereço final do arquivo com a sessão. O motor
// chama isto a cada tentativa. O token do captcha resolvido vem no fragmento do link.
func (p RapidgatorProvider) Resolve(ctx context.Context, rawURL, apiBase string) (Resolved, error) {
	token := captchaTokenFromURL(rawURL)
	client := flowClient(true)
	page, html, err := rapidgatorPage(ctx, client, rawURL, apiBase)
	if err != nil {
		return Resolved{}, err
	}
	if err := rapidgatorVerdict(html, page, token); err != nil {
		return Resolved{}, err
	}
	base := baseURL(apiBase, "GDL_RAPIDGATOR_API", rapidgatorDefaultBase)
	size := rapidgatorSizeOf(html)
	timerURL, captchaPage := jsString(html, "startTimerUrl"), jsString(html, "captchaUrl")
	if timerURL == "" {
		return p.withoutTimer(html, size, page, client)
	}
	fid, ok := firstMatch(html, rapidgatorFid)
	if !ok {
		return Resolved{}, fmt.Errorf("Rapidgator não expôs o identificador interno deste arquivo")
	}
	sid, err := rapidgatorStartTimer(ctx, client, base, timerURL, fid, page, jsNumber(html, "secs"))
	if err != nil {
		return Resolved{}, err
	}
	getURL := jsString(html, "getDownloadUrl")
	if getURL == "" {
		getURL = "/download/AjaxGetDownloadLink"
	}
	direct, err := rapidgatorLink(ctx, client, base, getURL, sid, captchaPage, page, token)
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
	html, err := getPage(ctx, client, captchaPage, referer)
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
