package sites

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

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
	html, err := fetchPage(ctx, client, clean, "")
	return clean, html, err
}

// FileInfo lê a página: nome e tamanho. Arquivo apagado, espera por IP e captcha viram os erros
// que o motor entende (como no Rust, a página já pode pedir captcha ou espera).
func (p RapidgatorProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	client = flowClient(client)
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
