package sites

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"sync"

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
	html, err := fetchPage(ctx, client, page, "")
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
			html, err := fetchPage(ctx, client, rebase(file.SourceURL, baseURL(apiBase, "GDL_BRFILES_API", "")), "")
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
	html, err := fetchPage(ctx, flowClient(client), rebase(strings.SplitN(rawURL, "#", 2)[0], baseURL(apiBase, "GDL_BRFILES_API", "")), "")
	if err != nil {
		return models.FileInfo{}, err
	}
	name := brfilesName(html)
	return models.FileInfo{Filename: safeDiskName(name, "arquivo_brfiles"), Size: brfilesSizeOf(html)}, nil
}
