package providers

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// SendNowProvider implementa as regras do Send.now; o download passa pelo helper de
// navegador do Electron (sendnow_helper.go) e depois por um POST no site.
type SendNowProvider struct{}

const sendNowHome = "https://send.now/"

var sendNowHosts = []string{"send.now", "www.send.now"}

// sendNowTargetType separa links de arquivo único (/d/<id> ou /<id>) dos de pasta (/s/<id>/<nome>).
type sendNowTargetType string

const (
	sendNowFile   sendNowTargetType = "file"
	sendNowFolder sendNowTargetType = "folder"
)

// SendNowTarget é o alvo que ParseTarget extraiu da URL: tipo, URL sem fragmento, nome da
// pasta e id do arquivo ou da pasta.
type SendNowTarget struct {
	Type sendNowTargetType
	URL  string
	Name string
	ID   string
}

// SendNowFile é um arquivo listado numa página de pasta do Send.now, com id curto, nome
// sanitizado, tamanho e a URL /<id> que o representa.
type SendNowFile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Size      uint64 `json:"size"`
	SourceURL string `json:"sourceUrl"`
}

// Matches aceita só links send.now cujo caminho ParseTarget reconhece (pasta /s/...,
// arquivo /d/... ou um código alfanumérico solto de 6+ caracteres).
func (p SendNowProvider) Matches(rawURL string) bool {
	if !HostMatches(rawURL, sendNowHosts) {
		return false
	}
	return p.ParseTarget(rawURL) != nil
}

// ParseTarget classifica o link do Send.now: /s/<id>/<nome> é pasta, /d/<id> e /<código> são
// arquivo; o nome da pasta é decodificado de HTML e o fragmento é cortado.
func (p SendNowProvider) ParseTarget(rawURL string) *SendNowTarget {
	if !HostMatches(rawURL, sendNowHosts) {
		return nil
	}
	segs := PathSegments(rawURL)
	switch {
	case len(segs) >= 3 && segs[0] == "s" && segs[1] != "":
		// /s/{folder_id}/{folder_name}
		name := sendNowDecodeHTML(segs[2])
		// strip fragment already via ParseURL
		clean := strings.Split(rawURL, "#")[0]
		return &SendNowTarget{Type: sendNowFolder, URL: clean, Name: name, ID: segs[1]}
	case len(segs) >= 2 && segs[0] == "d" && segs[1] != "":
		return &SendNowTarget{Type: sendNowFile, ID: segs[1]}
	case len(segs) == 1 && len(segs[0]) >= 6 && isAlphanumeric(segs[0]):
		return &SendNowTarget{Type: sendNowFile, ID: segs[0]}
	default:
		return nil
	}
}

// sendNowDecodeHTML troca as entidades HTML mais comuns (&amp;, &quot;, &#039;, &lt;, &gt;)
// pelos caracteres reais e faz TrimSpace.
func sendNowDecodeHTML(value string) string {
	replacer := strings.NewReplacer("&amp;", "&", "&quot;", "\"", "&#039;", "'", "&lt;", "<", "&gt;", ">")
	return strings.TrimSpace(replacer.Replace(value))
}

// isAlphanumeric diz se todos os caracteres são letras ou dígitos ASCII sem acento; usado
// para validar o código do arquivo e o downloadId vindo do helper.
func isAlphanumeric(s string) bool {
	for _, ch := range s {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')) {
			return false
		}
	}
	return true
}

// ResponseIsCloudflareChallenge reconhece a página de desafio do Cloudflare (HTTP 403 com
// \"Just a moment\" ou cf-mitigated no corpo), que o Send.now usa para barrar downloads automáticos.
func (p SendNowProvider) ResponseIsCloudflareChallenge(status int, body string) bool {
	return status == 403 && (strings.Contains(body, "Just a moment") || strings.Contains(body, "cf-mitigated"))
}

// FetchHTML faz o GET da página (até 2 MiB), transforma desafio do Cloudflare e status 400+
// em erros com mensagem em português, e devolve o HTML em texto.
func (p SendNowProvider) FetchHTML(client *http.Client, rawURL string) (string, error) {
	resp, err := client.Get(rawURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	text := string(body)
	if p.ResponseIsCloudflareChallenge(resp.StatusCode, text) {
		return "", fmt.Errorf("Send.now pediu a verificação do Cloudflare. Abra o link uma vez no navegador e tente novamente")
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("Send.now respondeu HTTP %d", resp.StatusCode)
	}
	return text, nil
}

// ParseFolderFiles lê as linhas <tr class=\"selectable\"> da página de pasta: cada uma traz o
// link /d/<id>, o nome (com tags removidas) e o tamanho em texto; linhas sem id ou nome são
// descartadas.
func (p SendNowProvider) ParseFolderFiles(html string) []SendNowFile {
	re := regexp.MustCompile(`(?is)<tr\b[^>]*\bclass\s*=\s*["'][^"']*\bselectable\b[^"']*["'][^>]*>.*?<a\b[^>]*\bhref\s*=\s*["']https?://(?:www\.)?send\.now/(?:d/)?([A-Za-z0-9]+)[^"']*["'][^>]*>\s*(.*?)\s*</a>.*?<span\b[^>]*>\s*([^<]+?)\s*</span>.*?</tr>`)
	if re == nil {
		return nil
	}
	var out []SendNowFile
	for _, m := range re.FindAllStringSubmatch(html, -1) {
		if len(m) < 4 {
			continue
		}
		id := strings.TrimSpace(m[1])
		rawName := regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(m[2], " ")
		name := SanitizeFilename(sendNowDecodeHTML(rawName), "arquivo_sendnow")
		if id == "" || name == "" {
			continue
		}
		size := ParseHumanSize(sendNowDecodeHTML(m[3]))
		out = append(out, SendNowFile{
			ID:        id,
			Name:      name,
			Size:      size,
			SourceURL: fmt.Sprintf("https://send.now/%s", id),
		})
	}
	return out
}

// IsDocumentResponse diz se a resposta é uma página/script e não o arquivo: só vale quando
// não há Content-Disposition de anexo e o Content-Type é HTML ou JavaScript.
func (p SendNowProvider) IsDocumentResponse(resp *http.Response) bool {
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	hasAttachment := resp.Header.Get("Content-Disposition") != ""
	return !hasAttachment && (strings.Contains(ct, "text/html") || strings.Contains(ct, "application/javascript") || strings.Contains(ct, "text/javascript"))
}

// FilenameFromContentDisposition lê filename ou filename* do Content-Disposition, desfaz
// %20 quando o valor está percent-encoded e devolve nil quando não há nome.
func (p SendNowProvider) FilenameFromContentDisposition(resp *http.Response) *string {
	cd := resp.Header.Get("Content-Disposition")
	if cd == "" {
		return nil
	}
	re := regexp.MustCompile(`(?i)filename\*?=(?:UTF-8''|")?([^;"]+)`)
	if m := re.FindStringSubmatch(cd); len(m) > 1 {
		decoded := m[1]
		// url decode if needed
		if strings.Contains(decoded, "%") {
			if u, err := regexp.Compile(`%[0-9A-Fa-f]{2}`); err == nil && u.MatchString(decoded) {
				// simple unescape
				decoded = strings.ReplaceAll(decoded, "%20", " ")
			}
		}
		decoded = strings.TrimSpace(strings.Trim(decoded, `"`))
		if decoded != "" {
			return &decoded
		}
	}
	return nil
}

// ProbeSingleFile resolve o link do arquivo com ResolveDirectURL e faz um GET com Range
// bytes=0-0 para ler o nome no Content-Disposition e o tamanho no Content-Range (ou
// Content-Length); status 400+ vira erro.
func (p SendNowProvider) ProbeSingleFile(client *http.Client, id string) (*string, uint64, error) {
	directURL, err := p.ResolveDirectURL(client, id)
	if err != nil {
		return nil, 0, err
	}
	req, _ := http.NewRequest("GET", directURL, nil)
	req.Header.Set("Referer", sendNowHome)
	req.Header.Set("Range", "bytes=0-0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, 0, fmt.Errorf("Send.now probe HTTP %d", resp.StatusCode)
	}
	name := p.FilenameFromContentDisposition(resp)
	var size uint64
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		if parts := strings.Split(cr, "/"); len(parts) > 1 {
			fmt.Sscanf(strings.TrimSpace(parts[len(parts)-1]), "%d", &size)
		}
	} else if cl := resp.Header.Get("Content-Length"); cl != "" {
		fmt.Sscanf(cl, "%d", &size)
		if resp.StatusCode == 206 {
			// content-length is 1, total is in content-range, but fallback
		}
	}
	return name, size, nil
}
