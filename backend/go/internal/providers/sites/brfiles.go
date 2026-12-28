package sites

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gdownloader-go/internal/models"
)

// BrfilesProvider baixa do BRFiles (brfiles.com/f/<código> é um arquivo; /d/<código> é uma pasta).
// O modo gratuito passa por uma página com contagem regressiva e um link "?pt=...", que serve o
// arquivo depois da espera; o site também impõe espera por IP e bloqueia downloads simultâneos.
type BrfilesProvider struct{}

// BrfilesFile é um arquivo de uma pasta do BRFiles (o tamanho vem da página de cada arquivo).
type BrfilesFile struct {
	Name      string
	Size      uint64
	SourceURL string
}

// BrfilesFolder é uma pasta compartilhada.
type BrfilesFolder struct {
	Name  string
	Files []BrfilesFile
}

// Padrões de leitura das páginas.
var (
	brfilesTitle      = regexp.MustCompile(`(?is)<title>\s*([^<]+?)\s*-\s*BRFiles\s*</title>`)
	brfilesSize       = regexp.MustCompile(`(?is)<p[^>]*class=["'][^"']*tamanho-arquivo[^"']*["'][^>]*>\s*([^<]+)\s*</p>`)
	brfilesWait       = regexp.MustCompile(`var\s+seconds\s*=\s*(\d+)`)
	brfilesPT         = regexp.MustCompile(`href=['"](https?://(?:www\.)?brfiles\.com[^'"]+\?pt=[^'"]+)['"]`)
	brfilesFree       = regexp.MustCompile(`(?is)<a[^>]*class=['"][^'"]*btn-free[^'"]*['"][^>]*href=['"]([^'"]+)['"]`)
	brfilesFolderName = regexp.MustCompile(`(?is)<h2[^>]*>\s*Arquivos contidos na pasta\s*([^<]+)\s*</h2>`)
	brfilesEntry      = regexp.MustCompile(`(?is)<a[^>]*class=["'][^"']*responsiveInfoTable[^"']*["'][^>]*href=["'](https?://(?:www\.)?brfiles\.com/f/[^"']+)["'][^>]*>\s*([^<]+)\s*</a>`)
	hoursPattern      = regexp.MustCompile(`(\d+)\s*hora`)
	minutesPattern    = regexp.MustCompile(`(\d+)\s*minuto`)
	secondsPattern    = regexp.MustCompile(`(\d+)\s*segundo`)
)

// Limites do fluxo gratuito.
const (
	brfilesDefaultWait = 45
	brfilesMaxWait     = 6 * 3600
	brfilesAttempts    = 6
	brfilesParallel    = 4
)

// Matches aceita brfiles.com/f/<código> e brfiles.com/d/<código>.
func (p BrfilesProvider) Matches(rawURL string) bool {
	if !HostMatches(rawURL, []string{"brfiles.com", "www.brfiles.com"}) {
		return false
	}
	segments := PathSegments(rawURL)
	return len(segments) >= 2 && (segments[0] == "f" || segments[0] == "d")
}

// IsFolderURL diz se o link é de uma pasta (/d/<código>).
func (p BrfilesProvider) IsFolderURL(rawURL string) bool {
	segments := PathSegments(rawURL)
	return len(segments) >= 2 && segments[0] == "d"
}

// Folder lê a pasta: o nome e, para cada arquivo, o nome e o tamanho da página dele (4 em paralelo).
func (p BrfilesProvider) Folder(ctx context.Context, client *http.Client, rawURL, apiBase string) (BrfilesFolder, error) {
	client = flowClient(client)
	page := rebase(strings.SplitN(rawURL, "#", 2)[0], baseURL(apiBase, "GDL_BRFILES_API", ""))
	html, err := getPage(ctx, client, page, "")
	if err != nil {
		return BrfilesFolder{}, err
	}
	name := "pasta_brfiles"
	if heading, ok := firstMatch(html, brfilesFolderName); ok && strings.TrimSpace(heading) != "" {
		name = decodeEntities(heading)
	}
	folder := BrfilesFolder{Name: safeDiskName(name, "pasta_brfiles")}
	for _, match := range brfilesEntry.FindAllStringSubmatch(html, -1) {
		entryName := safeDiskName(decodeEntities(match[2]), "arquivo_brfiles")
		folder.Files = append(folder.Files, BrfilesFile{Name: entryName, SourceURL: strings.TrimSpace(match[1])})
	}
	brfilesFillDetails(ctx, client, folder.Files, apiBase)
	return folder, nil
}

// brfilesFillDetails completa nome e tamanho de cada arquivo lendo a página dele. Uma página que
// falha deixa o arquivo com o nome da lista e tamanho zero (o download ainda funciona).
func brfilesFillDetails(ctx context.Context, client *http.Client, files []BrfilesFile, apiBase string) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, brfilesParallel)
	for i := range files {
		wg.Add(1)
		slots <- struct{}{}
		go func(file *BrfilesFile) {
			defer wg.Done()
			defer func() { <-slots }()
			html, err := getPage(ctx, client, rebase(file.SourceURL, baseURL(apiBase, "GDL_BRFILES_API", "")), "")
			if err != nil {
				return
			}
			if name := brfilesName(html); name != "" {
				file.Name = safeDiskName(name, file.Name)
			}
			file.Size = brfilesSizeOf(html)
		}(&files[i])
	}
	wg.Wait()
}

// brfilesName lê o nome do arquivo no título da página.
func brfilesName(html string) string {
	if title, ok := firstMatch(html, brfilesTitle); ok {
		return decodeEntities(title)
	}
	return ""
}

// brfilesSizeOf lê o tamanho ("1,5 GB") da página do arquivo.
func brfilesSizeOf(html string) uint64 {
	if text, ok := firstMatch(html, brfilesSize); ok {
		return ParseHumanSize(decodeEntities(text))
	}
	return 0
}

// FileInfo descreve o link: o arquivo (nome e tamanho da página) ou a pasta com um filho por arquivo.
func (p BrfilesProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	if p.IsFolderURL(rawURL) {
		folder, err := p.Folder(ctx, client, rawURL, apiBase)
		if err != nil {
			return models.FileInfo{}, err
		}
		var total uint64
		children := make([]models.FileChildInfo, 0, len(folder.Files))
		for _, file := range folder.Files {
			source, path := file.SourceURL, file.Name
			children = append(children, models.FileChildInfo{Filename: file.Name, Size: file.Size, Path: &path, SourceURL: &source})
			total += file.Size
		}
		return models.FileInfo{Filename: folder.Name, Size: total, IsFolder: true, Children: &children}, nil
	}
	html, err := getPage(ctx, flowClient(client), rebase(strings.SplitN(rawURL, "#", 2)[0], baseURL(apiBase, "GDL_BRFILES_API", "")), "")
	if err != nil {
		return models.FileInfo{}, err
	}
	name := brfilesName(html)
	return models.FileInfo{Filename: safeDiskName(name, "arquivo_brfiles"), Size: brfilesSizeOf(html)}, nil
}

// Resolve atravessa a página do modo gratuito: espera a contagem regressiva, abre o link "?pt="
// e repete (até 6 vezes) enquanto a página pedir mais espera ou trouxer outro botão. Quando o
// servidor responde com o arquivo, devolve esse endereço com os cookies da sessão. Se o site
// impõe espera por IP ou limite de download simultâneo, devolve RATE_LIMIT com o tempo certo.
func (p BrfilesProvider) Resolve(ctx context.Context, base *http.Client, rawURL, apiBase string) (Resolved, error) {
	page := rebase(strings.SplitN(rawURL, "#", 2)[0], baseURL(apiBase, "GDL_BRFILES_API", ""))
	client := flowClient(base)
	html, err := getPage(ctx, client, page, "")
	if err != nil {
		return Resolved{}, err
	}
	current, ok := firstMatch(html, brfilesPT)
	if !ok {
		return Resolved{}, fmt.Errorf("BRFiles não expôs o link gratuito desta página")
	}
	current = brfilesLocal(current, page)
	wait := brfilesInitialWait(html)
	steps := noRedirect(client)
	for attempt := 0; attempt < brfilesAttempts; attempt++ {
		if err := sleepContext(ctx, time.Duration(wait+1)*time.Second); err != nil {
			return Resolved{}, err
		}
		response, err := brfilesOpen(ctx, steps, current, page)
		if err != nil {
			return Resolved{}, err
		}
		// O servidor responde ao "?pt=" com um redirecionamento para o endereço do arquivo (com um
		// dl_token). O "?pt=" vale uma vez só: quem baixa precisa usar o endereço do redirecionamento.
		if target, ok := redirectTarget(response); ok {
			response.Body.Close()
			return Resolved{URL: target, Header: finalHeader(client, target, page)}, nil
		}
		if isFileResponse(response) {
			response.Body.Close()
			return Resolved{URL: current, Header: finalHeader(client, current, page)}, nil
		}
		next := pageText(response)
		if button, ok := firstMatch(next, brfilesFree); ok {
			current = brfilesLocal(button, page)
		}
		if seconds, ok := brfilesWaitOf(next); ok {
			wait = min(seconds, brfilesMaxWait)
			continue
		}
		if secs := rateLimitSeconds(next); secs > 0 {
			return Resolved{}, errRateLimit(secs, brfilesRateMessage(next))
		}
	}
	return Resolved{}, errRateLimit(max(wait, 60), "BRFiles ainda não liberou o arquivo gratuito. O host pode estar impondo espera por IP ou bloqueio por download simultâneo; o app vai revalidar automaticamente no próximo ciclo.")
}

// brfilesLocal troca o servidor de um link da página pelo da página aberta quando há override de
// teste (o link "?pt=" aponta para brfiles.com). Sem override, o link vale como está.
func brfilesLocal(link, page string) string {
	pageURL, err := url.Parse(page)
	if err != nil || strings.HasSuffix(pageURL.Hostname(), "brfiles.com") {
		return link
	}
	target, err := url.Parse(link)
	if err != nil {
		return link
	}
	if !target.IsAbs() {
		return pageURL.ResolveReference(target).String()
	}
	target.Scheme, target.Host = pageURL.Scheme, pageURL.Host
	return target.String()
}

// brfilesOpen pede o link e devolve a resposta sem baixar o corpo inteiro.
func brfilesOpen(ctx context.Context, client *http.Client, link, referer string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	setBrowserHeaders(request, referer)
	return client.Do(request)
}

// isFileResponse diz se a resposta é o arquivo (e não uma página): tem Content-Disposition ou
// um tipo que não é texto/HTML/JSON.
func isFileResponse(response *http.Response) bool {
	if response.Header.Get("Content-Disposition") != "" {
		return true
	}
	kind := strings.ToLower(response.Header.Get("Content-Type"))
	if kind == "" {
		return false
	}
	return !strings.HasPrefix(kind, "text/html") && !strings.HasPrefix(kind, "text/plain") && !strings.HasPrefix(kind, "application/json")
}

// brfilesWaitOf lê a contagem regressiva da página ("var seconds = 30").
func brfilesWaitOf(html string) (uint64, bool) {
	if text, ok := firstMatch(html, brfilesWait); ok {
		seconds, _ := strconv.ParseUint(text, 10, 64)
		return seconds, true
	}
	return 0, false
}

// brfilesInitialWait é a espera antes do primeiro pedido: a contagem da página, o tempo da
// mensagem de limite, ou 45 s.
func brfilesInitialWait(html string) uint64 {
	if seconds, ok := brfilesWaitOf(html); ok {
		return min(seconds, brfilesMaxWait)
	}
	if secs := rateLimitSeconds(html); secs > 0 {
		return min(secs, brfilesMaxWait)
	}
	return brfilesDefaultWait
}

// rateLimitSeconds lê "2 horas 5 minutos 10 segundos" de uma mensagem de limite e devolve o total
// em segundos. Zero se a página não fala de limite ou espera.
func rateLimitSeconds(html string) uint64 {
	text := strings.ToLower(plainText(html))
	if !mentionsLimit(text) {
		return 0
	}
	var total uint64
	for _, rule := range []struct {
		pattern *regexp.Regexp
		unit    uint64
	}{{hoursPattern, 3600}, {minutesPattern, 60}, {secondsPattern, 1}} {
		for _, match := range rule.pattern.FindAllStringSubmatch(text, -1) {
			value, _ := strconv.ParseUint(match[1], 10, 64)
			total += value * rule.unit
		}
	}
	return total
}

// mentionsLimit diz se o texto (em minúsculas) fala de espera, limite ou download simultâneo.
func mentionsLimit(text string) bool {
	for _, marker := range []string{"aguarde", "limite", "download simult", "outro download", "ip"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// brfilesRateMessage é o texto do site sobre o limite (ou uma frase padrão).
func brfilesRateMessage(html string) string {
	if text := plainText(html); mentionsLimit(strings.ToLower(text)) {
		return text
	}
	return "BRFiles limitou temporariamente este IP."
}
