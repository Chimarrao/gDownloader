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

// BruploadProvider baixa do BRUpload (brupload.net/<código> é um arquivo; /users/<dono>/<id> é uma
// pasta). O site é do tipo "XFileSharing": o botão grátis envia o passo download1, a página devolve
// uma contagem regressiva (e às vezes um captcha), e o passo download2 revela o link do arquivo.
type BruploadProvider struct{}

// BruploadFile é um arquivo de uma pasta do BRUpload (nome e tamanho vêm da página do arquivo).
type BruploadFile struct {
	Name      string
	Size      uint64
	SourceURL string
}

// BruploadFolder é uma pasta compartilhada.
type BruploadFolder struct {
	Name  string
	Files []BruploadFile
}

const (
	bruploadPlaceholder = "arquivo_brupload"
	bruploadParallel    = 4
	// bruploadMaxWait é a maior contagem regressiva que vale esperar dentro do download.
	bruploadMaxWait = 180
)

// Padrões de leitura das páginas.
var (
	bruploadEntry      = regexp.MustCompile(`(?is)href=["'](?:https?://(?:www\.)?brupload\.net)?/(?:d/)?([A-Za-z0-9]{8,})["']`)
	bruploadTitle      = regexp.MustCompile(`(?is)<title>\s*([^<]+?)\s*</title>`)
	bruploadFileTitle  = regexp.MustCompile(`(?is)<title>\s*Download\s+([^<]+?)\s*</title>`)
	bruploadSizeStat   = regexp.MustCompile(`(?is)<span class="statd">\s*(?:tamanho|size)\s*</span>\s*<span>\s*([^<]+)\s*</span>`)
	bruploadSizeTag    = regexp.MustCompile(`(?is)(?:tamanho|size)\s*:\s*</[^>]+>\s*<[^>]+>\s*([^<]+)\s*<`)
	bruploadSizeInline = regexp.MustCompile(`(?is)(?:tamanho|size)\s*:\s*([0-9][0-9.,]*\s*[KMGT]?B)`)
	bruploadError      = regexp.MustCompile(`(?is)<div class="err">\s*(.*?)\s*</div>`)
	bruploadWait       = []*regexp.Regexp{
		regexp.MustCompile(`class="seconds">\s*(\d+)\s*<`),
		regexp.MustCompile(`var\s+estimated_time\s*=\s*(\d+)`),
		regexp.MustCompile(`var\s+seconds\s*=\s*(\d+)`),
	}
	bruploadRecaptcha = regexp.MustCompile(`g-recaptcha[^>]+data-sitekey=["']([^"']+)["']`)
	bruploadHcaptcha  = regexp.MustCompile(`h-captcha[^>]+data-sitekey=["']([^"']+)["']`)
	bruploadDirect    = []*regexp.Regexp{
		regexp.MustCompile(`(?is)href=["'](https?://[^"']+)["'][^>]*class=["'][^"']*downloadbtn`),
		regexp.MustCompile(`(?is)href=["'](https?://[^"']+)["'][^>]*id=["']downloadbtn`),
		regexp.MustCompile(`(?is)window\.location\s*=\s*["'](https?://[^"']+)["']`),
		regexp.MustCompile(`(?is)document\.location\s*=\s*["'](https?://[^"']+)["']`),
	}
	bruploadCode = regexp.MustCompile(`^[A-Za-z0-9]{8,}$`)
)

// Matches aceita brupload.net/<código>, brupload.net/d/<código> e as pastas /users/<dono>/<id>.
func (p BruploadProvider) Matches(rawURL string) bool {
	if !HostMatches(rawURL, []string{"brupload.net", "www.brupload.net"}) {
		return false
	}
	return bruploadFileCode(rawURL) != "" || p.IsFolderURL(rawURL)
}

// IsFolderURL diz se o link é de uma pasta (/users/<dono>/<id>).
func (p BruploadProvider) IsFolderURL(rawURL string) bool {
	segments := PathSegments(rawURL)
	return len(segments) >= 3 && segments[0] == "users"
}

// bruploadFileCode lê o código do arquivo (8+ letras e números) de /<código> ou /d/<código>.
// Vazio se o caminho não for de um arquivo.
func bruploadFileCode(rawURL string) string {
	segments := PathSegments(rawURL)
	switch {
	case len(segments) == 1 && bruploadCode.MatchString(segments[0]):
		return segments[0]
	case len(segments) == 2 && segments[0] == "d" && bruploadCode.MatchString(segments[1]):
		return segments[1]
	}
	return ""
}

// bruploadPage é o endereço da página já sem o fragmento, com o servidor trocado quando há override.
func bruploadPage(rawURL, apiBase string) string {
	return rebase(strings.SplitN(rawURL, "#", 2)[0], baseURL(apiBase, "GDL_BRUPLOAD_API", ""))
}

// Folder lê a pasta: o nome e, para cada arquivo, o nome e o tamanho da página dele (4 em paralelo).
// Uma página que falha deixa o arquivo com o código como nome e tamanho zero (o download ainda
// funciona).
func (p BruploadProvider) Folder(ctx context.Context, client *http.Client, rawURL, apiBase string) (BruploadFolder, error) {
	client = flowClient(client)
	page := bruploadPage(rawURL, apiBase)
	html, err := getPage(ctx, client, page, "")
	if err != nil {
		return BruploadFolder{}, err
	}
	folder := BruploadFolder{Name: safeDiskName(bruploadFolderName(html, rawURL), "pasta_brupload")}
	seen := map[string]bool{}
	for _, match := range bruploadEntry.FindAllStringSubmatch(html, -1) {
		code := strings.TrimSpace(match[1])
		if seen[code] {
			continue
		}
		seen[code] = true
		folder.Files = append(folder.Files, BruploadFile{Name: code, SourceURL: "https://brupload.net/" + code})
	}
	if len(folder.Files) == 0 {
		return BruploadFolder{}, fmt.Errorf("Pasta do BRUpload vazia ou sem arquivos acessíveis")
	}
	bruploadFillDetails(ctx, client, folder.Files, apiBase)
	return folder, nil
}

// bruploadFolderName lê o <title> da pasta; sem título útil, usa o último pedaço do endereço.
func bruploadFolderName(html, rawURL string) string {
	if title, ok := firstMatch(html, bruploadTitle); ok {
		if name := decodeEntities(title); name != "" && !strings.Contains(strings.ToLower(name), "brupload") {
			return name
		}
	}
	if segments := PathSegments(rawURL); len(segments) > 0 {
		return segments[len(segments)-1]
	}
	return "pasta_brupload"
}

// bruploadFillDetails completa nome e tamanho de cada arquivo lendo a página dele.
func bruploadFillDetails(ctx context.Context, client *http.Client, files []BruploadFile, apiBase string) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, bruploadParallel)
	for i := range files {
		wg.Add(1)
		slots <- struct{}{}
		go func(file *BruploadFile) {
			defer wg.Done()
			defer func() { <-slots }()
			name, size, err := bruploadDetails(ctx, client, bruploadPage(file.SourceURL, apiBase), file.Name)
			if err != nil {
				return
			}
			file.Name, file.Size = safeDiskName(name, file.Name), size
		}(&files[i])
	}
	wg.Wait()
}

// bruploadDetails lê nome e tamanho de um arquivo. A página inicial nem sempre traz o tamanho; o
// passo download1 (o mesmo clique do modo grátis) o revela, e só é pedido quando o tamanho veio zero.
func bruploadDetails(ctx context.Context, client *http.Client, page, fallbackName string) (string, uint64, error) {
	html, err := getPage(ctx, client, page, "")
	if err != nil {
		return "", 0, err
	}
	name, ok := bruploadName(html)
	if !ok {
		name = fallbackName
	}
	size := bruploadSizeOf(html)
	if size > 0 {
		return name, size, nil
	}
	response, err := postForm(ctx, client, page, page, bruploadStep1(html, page))
	if err != nil || response.StatusCode >= 400 {
		if response != nil {
			response.Body.Close()
		}
		return name, 0, nil
	}
	next := pageText(response)
	if name == bruploadPlaceholder || name == fallbackName {
		if fromStep, ok := bruploadName(next); ok {
			name = fromStep
		}
	}
	return name, bruploadSizeOf(next), nil
}

// bruploadName lê o nome do arquivo: o campo escondido "fname" ou o título "Download <nome>".
func bruploadName(html string) (string, bool) {
	if value, ok := hiddenInput(html, "fname"); ok && strings.TrimSpace(value) != "" {
		return value, true
	}
	if title, ok := firstMatch(html, bruploadFileTitle); ok {
		if name := decodeEntities(title); name != "" {
			return name, true
		}
	}
	return "", false
}

// bruploadSizeOf lê o tamanho ("1,5 GB") da página; zero se não achar.
func bruploadSizeOf(html string) uint64 {
	for _, pattern := range []*regexp.Regexp{bruploadSizeStat, bruploadSizeTag, bruploadSizeInline} {
		if text, ok := firstMatch(html, pattern); ok {
			if size := ParseHumanSize(decodeEntities(text)); size > 0 {
				return size
			}
		}
	}
	return 0
}

// FileInfo descreve o link: o arquivo (nome e tamanho da página) ou a pasta com um filho por arquivo.
func (p BruploadProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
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
	if bruploadFileCode(rawURL) == "" {
		return models.FileInfo{}, fmt.Errorf("URL do BRUpload inválida")
	}
	name, size, err := bruploadDetails(ctx, flowClient(client), bruploadPage(rawURL, apiBase), bruploadPlaceholder)
	if err != nil {
		return models.FileInfo{}, err
	}
	return models.FileInfo{Filename: safeDiskName(name, bruploadPlaceholder), Size: size}, nil
}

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
	initial, err := getPage(ctx, client, page, "")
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
