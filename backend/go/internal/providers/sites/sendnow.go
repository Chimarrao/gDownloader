package sites

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"gdownloader-go/internal/models"
)

// SendNowProvider baixa do Send.now (send.now/<código>, /d/<código> e pastas /s/<id>/<nome>). O site
// fica atrás do Cloudflare: o endereço temporário do arquivo sai de um helper de navegador do
// Electron, que mantém a sessão; daí em diante o download é direto, sem cookies do usuário.
type SendNowProvider struct{}

// Endereços do site; GDL_SENDNOW_API aponta o e2e para um servidor local.
const sendNowHome = "https://send.now/"

var sendNowHosts = []string{"send.now", "www.send.now"}

// sendNowManualMarker é o aviso do helper quando o Cloudflare pede uma confirmação humana.
const sendNowManualMarker = "SENDNOW_MANUAL_VERIFICATION_REQUIRED"

// SendNowFile é um arquivo da pasta, com o link individual (/<id>) que a seleção usa.
type SendNowFile struct {
	ID        string
	Name      string
	Size      uint64
	SourceURL string
}

// sendNowTarget é o que se lê do link: uma pasta (URL e nome) ou um arquivo (id).
type sendNowTarget struct {
	Folder bool
	URL    string
	Name   string
	ID     string
}

var (
	sendNowFolderRow   = regexp.MustCompile(`(?is)<tr\b[^>]*\bclass\s*=\s*["'][^"']*\bselectable\b[^"']*["'][^>]*>.*?<a\b[^>]*\bhref\s*=\s*["']https?://(?:www\.)?send\.now/(?:d/)?([A-Za-z0-9]+)[^"']*["'][^>]*>\s*(.*?)\s*</a>.*?<span\b[^>]*>\s*([^<]+?)\s*</span>.*?</tr>`)
	sendNowTitle       = regexp.MustCompile(`(?is)<title>\s*(.*?)\s*(?:-|–)\s*Send(?:\.now|\.cm)`)
	sendNowDisposition = regexp.MustCompile(`(?i)filename\*?=(?:UTF-8''|")?([^;"]+)`)
)

// Matches aceita as três formas de link do Send.now.
func (p SendNowProvider) Matches(rawURL string) bool {
	return p.parseTarget(rawURL) != nil
}

// parseTarget classifica o link: /s/<id>/<nome> é pasta; /d/<id> e /<código> são arquivo.
func (p SendNowProvider) parseTarget(rawURL string) *sendNowTarget {
	if !HostMatches(rawURL, sendNowHosts) {
		return nil
	}
	segments := PathSegments(rawURL)
	switch {
	case len(segments) >= 3 && segments[0] == "s" && segments[1] != "":
		return &sendNowTarget{Folder: true, URL: strings.SplitN(rawURL, "#", 2)[0], Name: decodeEntities(segments[2]), ID: segments[1]}
	case len(segments) >= 2 && segments[0] == "d" && segments[1] != "":
		return &sendNowTarget{ID: segments[1]}
	case len(segments) == 1 && len(segments[0]) >= 6 && isAlphanumeric(segments[0]):
		return &sendNowTarget{ID: segments[0]}
	}
	return nil
}

// isAlphanumeric diz se o texto só tem letras e números ASCII.
func isAlphanumeric(text string) bool {
	for _, ch := range text {
		if (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') && (ch < '0' || ch > '9') {
			return false
		}
	}
	return true
}

// sendNowPage lê uma página do site. O desafio do Cloudflare (403 "Just a moment") vira um aviso
// claro: não é um link removido.
func sendNowPage(ctx context.Context, client *http.Client, pageURL string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", err
	}
	setBrowserHeaders(request, "")
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	status := response.StatusCode
	body := pageText(response)
	if status == http.StatusForbidden && (strings.Contains(body, "Just a moment") || strings.Contains(body, "cf-mitigated")) {
		return "", fmt.Errorf("Send.now pediu a verificação do Cloudflare. Abra o link uma vez no navegador e tente novamente; não é um link removido.")
	}
	if status >= 400 {
		return "", fmt.Errorf("Send.now respondeu HTTP %d", status)
	}
	return body, nil
}

// sendNowFolderFiles lê as linhas da página de pasta: id, nome (sem marcas) e tamanho.
func sendNowFolderFiles(html string) []SendNowFile {
	var files []SendNowFile
	for _, match := range sendNowFolderRow.FindAllStringSubmatch(html, -1) {
		id := strings.TrimSpace(match[1])
		name := decodeEntities(tagPattern.ReplaceAllString(match[2], " "))
		if id == "" || name == "" {
			continue
		}
		files = append(files, SendNowFile{
			ID: id, Name: safeDiskName(name, "arquivo_sendnow"),
			Size: ParseHumanSize(decodeEntities(match[3])), SourceURL: "https://send.now/" + id,
		})
	}
	return files
}

// Folder lê a pasta compartilhada: o nome (do link) e os arquivos (da página).
func (p SendNowProvider) Folder(ctx context.Context, client *http.Client, rawURL, apiBase string) (string, []SendNowFile, error) {
	target := p.parseTarget(rawURL)
	if target == nil || !target.Folder {
		return "", nil, fmt.Errorf("URL do Send.now inválida: %s", rawURL)
	}
	html, err := sendNowPage(ctx, flowClient(client), rebase(target.URL, baseURL(apiBase, "GDL_SENDNOW_API", "")))
	if err != nil {
		return "", nil, err
	}
	files := sendNowFolderFiles(html)
	if len(files) == 0 {
		return "", nil, fmt.Errorf("Send.now: nenhum arquivo encontrado nesta pasta")
	}
	return safeDiskName(target.Name, "pasta_sendnow"), files, nil
}

// sendNowInfoCache guarda o nome e o tamanho de um arquivo por alguns minutos: ler isso exige
// resolver o link pelo helper (abre o navegador do app), e o motor lê o link a cada tentativa.
var (
	sendNowInfoMu    sync.Mutex
	sendNowInfoCache = map[string]sendNowCachedInfo{}
)

type sendNowCachedInfo struct {
	info models.FileInfo
	at   time.Time
}

const sendNowInfoTTL = 10 * time.Minute

// FileInfo descreve o link: a pasta com um filho por arquivo, ou o arquivo (nome e tamanho lidos
// do primeiro byte do link temporário; o nome da página é o plano B).
func (p SendNowProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	target := p.parseTarget(rawURL)
	if target == nil {
		return models.FileInfo{}, fmt.Errorf("URL do Send.now inválida: %s", rawURL)
	}
	if target.Folder {
		return p.folderInfo(ctx, client, rawURL, apiBase)
	}
	sendNowInfoMu.Lock()
	cached, found := sendNowInfoCache[target.ID]
	sendNowInfoMu.Unlock()
	if found && time.Since(cached.at) < sendNowInfoTTL {
		return cached.info, nil
	}
	info, err := p.fileInfo(ctx, flowClient(client), target.ID, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	sendNowInfoMu.Lock()
	sendNowInfoCache[target.ID] = sendNowCachedInfo{info: info, at: time.Now()}
	sendNowInfoMu.Unlock()
	return info, nil
}

// folderInfo monta a pasta para o Capturador.
func (p SendNowProvider) folderInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	name, files, err := p.Folder(ctx, client, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	var total uint64
	children := make([]models.FileChildInfo, 0, len(files))
	for _, file := range files {
		source := file.SourceURL
		children = append(children, models.FileChildInfo{Filename: file.Name, Size: file.Size, SourceURL: &source})
		total += file.Size
	}
	return models.FileInfo{Filename: name, Size: total, IsFolder: true, Children: &children}, nil
}

// fileInfo lê um arquivo: resolve o link temporário e pede o primeiro byte (Range 0-0) para ler o
// nome no Content-Disposition e o tamanho no Content-Range, sem começar o download.
func (p SendNowProvider) fileInfo(ctx context.Context, client *http.Client, id, apiBase string) (models.FileInfo, error) {
	var headerName string
	var size uint64
	resolved, probeErr := p.Resolve(ctx, client, id, apiBase)
	if probeErr == nil {
		headerName, size, probeErr = sendNowProbe(ctx, client, resolved)
	}
	pageName := ""
	if html, err := sendNowPage(ctx, client, rebase("https://send.now/"+id, baseURL(apiBase, "GDL_SENDNOW_API", ""))); err == nil {
		if title, ok := firstMatch(html, sendNowTitle); ok {
			if name := decodeEntities(title); name != "" && !strings.EqualFold(name, "file") {
				pageName = name
			}
		}
	}
	if probeErr != nil && pageName == "" {
		return models.FileInfo{}, probeErr
	}
	name := headerName
	if name == "" {
		name = pageName
	}
	return models.FileInfo{Filename: safeDiskName(name, "sendnow_"+id), Size: size}, nil
}

// sendNowProbe pede o primeiro byte do link e devolve o nome e o tamanho do arquivo.
func sendNowProbe(ctx context.Context, client *http.Client, resolved Resolved) (string, uint64, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, resolved.URL, nil)
	if err != nil {
		return "", 0, err
	}
	request.Header = resolved.Header.Clone()
	request.Header.Set("Range", "bytes=0-0")
	response, err := client.Do(request)
	if err != nil {
		return "", 0, err
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		return "", 0, fmt.Errorf("Send.now probe HTTP %d", response.StatusCode)
	}
	var size uint64
	if rangeText := response.Header.Get("Content-Range"); strings.Contains(rangeText, "/") {
		_, _ = fmt.Sscanf(rangeText[strings.LastIndex(rangeText, "/")+1:], "%d", &size)
	} else if response.StatusCode == http.StatusOK {
		size = uint64(max(response.ContentLength, 0))
	}
	return dispositionName(response), size, nil
}

// dispositionName lê o nome do arquivo no Content-Disposition (filename ou filename*), decodificado.
func dispositionName(response *http.Response) string {
	match := sendNowDisposition.FindStringSubmatch(response.Header.Get("Content-Disposition"))
	if match == nil {
		return ""
	}
	name := strings.TrimSpace(match[1])
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	return strings.TrimSpace(name)
}
