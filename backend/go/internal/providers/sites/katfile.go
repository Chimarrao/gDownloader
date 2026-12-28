package sites

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"gdownloader-go/internal/models"
)

// KatfileProvider baixa do Katfile (katfile.ws, .com e .space: /<código>). O site limita o modo
// gratuito por IP (um arquivo a cada 2 h) e exige captcha: o helper de navegador do Electron
// resolve (com os solvers e, se o usuário ligou, o Tor) e baixa; o motor Go conduz o job.
type KatfileProvider struct{}

var (
	katfileName  = regexp.MustCompile(`(?is)<input[^>]*name=["']fname["'][^>]*value=["']([^"']+)["']`)
	katfileFsize = regexp.MustCompile(`(?is)<span[^>]*id=["']fsize["'][^>]*>\s*([^<]+)\s*</span>`)
	katfileUnit  = regexp.MustCompile(`([0-9]+(?:[.,][0-9]+)?)\s*(KB|MB|GB|TB)`)
)

var katfileHosts = []string{"katfile.ws", "www.katfile.ws", "katfile.com", "www.katfile.com", "katfile.space", "www.katfile.space"}

// Matches aceita <host>/<código> com 8 ou mais letras e números e nenhum outro segmento.
func (p KatfileProvider) Matches(rawURL string) bool {
	if !HostMatches(rawURL, katfileHosts) {
		return false
	}
	segments := PathSegments(rawURL)
	return len(segments) == 1 && len(segments[0]) >= 8 && isAlphanumeric(segments[0])
}

// FileInfo lê a página do arquivo (HTTP simples, sem navegador): nome no campo fname e tamanho no
// #fsize. A página mostra um tamanho arredondado; o exato só o navegador conhece, ao baixar.
func (p KatfileProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	html, err := fetchPage(ctx, flowClient(client), rebase(strings.SplitN(rawURL, "#", 2)[0], baseURL(apiBase, "GDL_KATFILE_API", "")), "")
	if err != nil {
		return models.FileInfo{}, err
	}
	lower := strings.ToLower(html)
	for _, marker := range []string{"404-remove.png", "file has been removed", "file not found", "such file does not exist"} {
		if strings.Contains(lower, marker) {
			return models.FileInfo{}, errRemoved("Katfile")
		}
	}
	name := ""
	if found, ok := firstMatch(html, katfileName); ok {
		name = decodeEntities(found)
	}
	return models.FileInfo{Filename: safeDiskName(name, "arquivo_katfile"), Size: katfileSize(html)}, nil
}

// katfileSize lê o tamanho do #fsize, ou o primeiro número com unidade da página.
func katfileSize(html string) uint64 {
	if text, ok := firstMatch(html, katfileFsize); ok {
		if size := ParseHumanSize(decodeEntities(text)); size > 0 {
			return size
		}
	}
	if match := katfileUnit.FindStringSubmatch(html); match != nil {
		return ParseHumanSize(match[1] + " " + match[2])
	}
	return 0
}
