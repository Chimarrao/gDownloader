package sites

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// Portado de backend/src/providers/1fichier.rs — 1Fichier free download + folder + resolved link cache.

// FichierProvider reúne as regras de reconhecimento, extração de metadados e tratamento de erros do serviço de arquivos 1Fichier, que hospeda downloads gratuitos e pastas compartilhadas.
type FichierProvider struct{}

// Matches reconhece URLs cujo host é 1fichier.com ou um subdomínio, aceitando o domínio principal e espelhos hospedados por ele.
func (p FichierProvider) Matches(rawURL string) bool {
	u := ParseURL(rawURL)
	if u == nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "1fichier.com" || strings.HasSuffix(host, ".1fichier.com")
}

// ExtractDownloadPage devolve a própria URL normalizada quando ela já é a página de download do 1Fichier, sem transformar o endereço recebido.
func (p FichierProvider) ExtractDownloadPage(rawURL string) *string {
	if !p.Matches(rawURL) {
		return nil
	}
	normalized := strings.TrimSpace(rawURL)
	if normalized == "" {
		return nil
	}
	return &normalized
}

// ExtractFolderName procura no HTML o título da pasta no bloco div com classe bh3 e, se não encontrar, tenta a variante "bh3 alc" delimitada por uma div simples; devolve nil sem texto útil.
func (p FichierProvider) ExtractFolderName(html string) *string {
	re := regexp.MustCompile(`(?is)<div\b[^>]*\bclass\s*=\s*["'][^"']*\bbh3\b[^"']*["'][^>]*>.*?<span\b[^>]*>(.*?)</span>`)
	if m := re.FindStringSubmatch(html); len(m) > 1 {
		name := fichierHTMLToText(m[1])
		if name != "" {
			return &name
		}
	}
	if v := fichierExtractBetween(html, `<div class="bh3 alc">`, `</div>`); v != nil {
		text := fichierHTMLToText(*v)
		if text != "" {
			return &text
		}
	}
	return nil
}

// ExtractFilenameAndSize escolhe o nome do arquivo pela ordem: span em negrito, tag title sem o sufixo " - 1fichier.com" e, por último, o fallback recebido; o tamanho vem do span em itálico convertido por fichierParseHumanSize.
func (p FichierProvider) ExtractFilenameAndSize(html, fallbackName string) (string, uint64) {
	if name, size, ok := fichierTierNameAndSize(html); ok {
		return name, size
	}
	var filename string
	if v := fichierExtractBetween(html, `<span style="font-weight:bold">`, `</span>`); v != nil {
		decoded := fichierDecodeBasicHTMLEntities(*v)
		if strings.TrimSpace(decoded) != "" {
			filename = decoded
		}
	}
	if filename == "" {
		if v := fichierExtractBetween(html, "<title>", "</title>"); v != nil {
			cleaned := strings.ReplaceAll(*v, " - 1fichier.com", "")
			cleaned = strings.TrimSpace(cleaned)
			// "1fichier.com: Cloud Storage" é o título do site inteiro (a página do limite diário e a
			// de erro o usam), não o nome do arquivo.
			if cleaned != "" && !strings.Contains(cleaned, "Cloud Storage") {
				filename = cleaned
			}
		}
	}
	if filename == "" {
		filename = fallbackName
	}
	var humanSize string
	if v := fichierExtractBetween(html, `<span style="font-size:0.9em;font-style:italic">`, `</span>`); v != nil {
		humanSize = *v
	}
	size := fichierParseHumanSize(humanSize)
	return filename, size
}

// fichierTier lê o layout atual da página do arquivo: o nome em <span class="tier-name"> e o tamanho em
// <span class="tier-feat"> (o 1Fichier redesenhou a página; o layout antigo continua aceito abaixo).
var (
	fichierTierName = regexp.MustCompile(`(?is)<span\b[^>]*\bclass\s*=\s*["']tier-name["'][^>]*>(.*?)</span>`)
	fichierTierSize = regexp.MustCompile(`(?is)<span\b[^>]*\bclass\s*=\s*["']tier-feat["'][^>]*>(.*?)</span>`)
)

// fichierTierNameAndSize devolve nome e tamanho do layout atual; ok é false se a página não é dele.
func fichierTierNameAndSize(html string) (string, uint64, bool) {
	name, found := firstMatch(html, fichierTierName)
	if !found || strings.TrimSpace(plainText(name)) == "" {
		return "", 0, false
	}
	size, _ := firstMatch(html, fichierTierSize)
	return plainText(name), fichierParseHumanSize(plainText(size)), true
}

// HasDailyLimit detecta o aviso de que este IP já baixou o máximo de arquivos grátis do dia
// ("You already downloaded for free more than 10 files today").
func (p FichierProvider) HasDailyLimit(html string) bool {
	return strings.Contains(html, "already downloaded for free more than") ||
		strings.Contains(html, "files today")
}

// ExtractWaitSeconds tenta primeiro o contador numérico do script "var ct = ", depois a frase textual "wait N unit" e, se ambos falharem, delega ao extrator genérico ExtractWaitSecondsFromText.
func (p FichierProvider) ExtractWaitSeconds(html string) *uint64 {
	if v := fichierExtractScriptWaitSeconds(html); v != nil {
		return v
	}
	if v := fichierExtractWordWaitSeconds(html); v != nil {
		return v
	}
	return ExtractWaitSecondsFromText(html)
}

// HasFreeSlotError detecta avisos em inglês de que os slots gratuitos do 1Fichier estão ocupados ou de que o visitante precisa entrar na conta para prosseguir.
func (p FichierProvider) HasFreeSlotError(html string) bool {
	return strings.Contains(html, "All free guest slots are currently in use") ||
		strings.Contains(html, "Sign in instantly to continue your download")
}

// HasRestrictedAccessError procura mensagens de bloqueio do 1Fichier por infraestrutura profissional, rede de datacenter ou VPN, incluindo o texto em francês "Accès restreint".
func (p FichierProvider) HasRestrictedAccessError(html string) bool {
	return strings.Contains(html, "professional infrastructure detected") ||
		strings.Contains(html, "Accès restreint") ||
		strings.Contains(html, "professional network infrastructures")
}

// IsFolderPage identifica uma página de diretório compartilhado pelo prefixo /dir/ na URL ou pelos textos de listagem "liste des fichiers" e "file list" no HTML.
func (p FichierProvider) IsFolderPage(rawURL, html string) bool {
	return strings.Contains(rawURL, "/dir/") || strings.Contains(html, "liste des fichiers") || strings.Contains(html, "file list")
}

// FichierChildInfo descreve cada arquivo listado em uma pasta do 1Fichier: nome sanitizado, tamanho em bytes, URL de origem do link e caminho relativo dentro da pasta.
type FichierChildInfo struct {
	Filename  string
	Size      uint64
	SourceURL string
	Path      string
}

// ExtractFolderChildren percorre as células td com classe file-obj que trazem um link https://1fichier.com/?..., extrai nome e tamanho da linha seguinte e ignora registros sem nome ou URL válidos.
func (p FichierProvider) ExtractFolderChildren(html string) []FichierChildInfo {
	re := regexp.MustCompile(`(?is)<td\b[^>]*\bclass\s*=\s*["'][^"']*\bfile-obj\b[^"']*["'][^>]*>\s*<a\b[^>]*\bhref\s*=\s*["'](https://1fichier\.com/\?[^"']+)["'][^>]*>(.*?)</a>\s*</td>\s*<td\b[^>]*>\s*([^<]+)`)
	if re == nil {
		return nil
	}
	var out []FichierChildInfo
	for _, m := range re.FindAllStringSubmatch(html, -1) {
		if len(m) < 4 {
			continue
		}
		url := strings.TrimSpace(m[1])
		filename := SanitizeFilename(fichierHTMLToText(strings.TrimSpace(m[2])), "arquivo_1fichier")
		size := fichierParseHumanSize(fichierDecodeBasicHTMLEntities(strings.TrimSpace(m[3])))
		if filename == "" || url == "" {
			continue
		}
		out = append(out, FichierChildInfo{
			Filename:  filename,
			Size:      size,
			SourceURL: url,
			Path:      filename,
		})
	}
	return out
}

// ExtractDirectLink procura primeiro âncoras com classe btn-orange apontando para http(s) e, se nenhuma passar no filtro de plausibilidade, varre qualquer atributo href ao longo do HTML.
func (p FichierProvider) ExtractDirectLink(html string) *string {
	patterns := []string{
		`(?is)<a\b[^>]*class="[^"]*btn-orange[^"]*"[^>]*href="(https?://[^"]+)"`,
		`(?is)<a\b[^>]*href="(https?://[^"]+)"[^>]*class="[^"]*btn-orange[^"]*"`,
	}
	for _, pat := range patterns {
		re := regexp.MustCompile(pat)
		if m := re.FindStringSubmatch(html); len(m) > 1 {
			href := m[1]
			if fichierIsPlausibleDirectLink(href) {
				return &href
			}
		}
	}
	cursor := html
	for {
		pos := strings.Index(cursor, `href="`)
		if pos < 0 {
			break
		}
		rest := cursor[pos+6:]
		end := strings.Index(rest, `"`)
		if end < 0 {
			break
		}
		href := rest[:end]
		if strings.HasPrefix(href, "http") && fichierIsPlausibleDirectLink(href) {
			return &href
		}
		cursor = rest[end+1:]
	}
	return nil
}

// IsBinaryResponse considera binária qualquer resposta com Content-Disposition preenchido ou cujo Content-Type exista e não contenha text/html, distinguindo download de página web.
func (p FichierProvider) IsBinaryResponse(resp *http.Response) bool {
	if resp.Header.Get("Content-Disposition") != "" {
		return true
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct == "" {
		return false
	}
	return !strings.Contains(ct, "text/html")
}

// ProbeFileInfo faz GET na página do 1Fichier e classifica a resposta: erro de acesso restrito ou espera acima de 90 segundos vira falha explícita, listagem de diretório vira pasta com filhos extraídos, e o restante vira arquivo único com nome e tamanho.
func (p FichierProvider) ProbeFileInfo(client *http.Client, pageURL string) (string, uint64, bool, []FichierChildInfo, error) {
	resp, err := client.Get(pageURL)
	if err != nil {
		return "", 0, false, nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	html := string(body)
	if p.HasRestrictedAccessError(html) {
		return "", 0, false, nil, fmt.Errorf("1Fichier bloqueou este IP para download gratuito (VPN/proxy/Tor detectado)")
	}
	if wait := p.ExtractWaitSeconds(html); wait != nil && *wait > 90 {
		return "", 0, false, nil, fmt.Errorf("RATE_LIMIT:%d:1Fichier: aguarde %d minutos", *wait, *wait/60)
	}
	if p.IsFolderPage(pageURL, html) {
		children := p.ExtractFolderChildren(html)
		var folderName string
		if n := p.ExtractFolderName(html); n != nil {
			folderName = *n
		} else if v := fichierExtractBetween(html, "<title>", "</title>"); v != nil {
			folderName = *v
		} else {
			folderName = "pasta_1fichier"
		}
		return SanitizeFilename(folderName, "pasta_1fichier"), 0, true, children, nil
	}
	fallback := "arquivo_1fichier"
	filename, size := p.ExtractFilenameAndSize(html, fallback)
	return SanitizeFilename(filename, fallback), size, false, nil, nil
}
