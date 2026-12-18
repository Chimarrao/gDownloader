package providers

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// Este arquivo reúne a leitura das páginas do Google Drive: classificação da resposta,
// limpeza de HTML, extração do JSON _DRIVE_ivd, decodificação de strings JS e o formulário
// de confirmação de download.

// isBinaryResponse diz se a resposta é o arquivo e não uma página: Content-Disposition
// presente ou Content-Type que não seja HTML conta como arquivo.
func isBinaryResponse(resp *http.Response) bool {
	if resp.Header.Get("Content-Disposition") != "" {
		return true
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct == "" {
		return false
	}
	return !strings.Contains(ct, "text/html")
}

// isHTMLResponse diz se o Content-Type da resposta é HTML, o sinal de que o Drive devolveu
// uma página (confirmação, cota ou erro) em vez do arquivo.
func isHTMLResponse(resp *http.Response) bool {
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	return strings.Contains(ct, "text/html")
}

// decodeHTML troca as entidades HTML usuais (&amp;, &quot;, &#039;, &#39;, &lt;, &gt;) pelos
// caracteres reais, sem tocar em outras entidades.
func decodeHTML(value string) string {
	replacer := strings.NewReplacer("&amp;", "&", "&quot;", "\"", "&#039;", "'", "&#39;", "'", "&lt;", "<", "&gt;", ">")
	return replacer.Replace(value)
}

// stripHTML remove tags HTML, decodifica entidades e junta os espaços em um único para
// transformar um trecho da página em texto legível.
func stripHTML(value string) string {
	re := regexp.MustCompile(`(?is)<[^>]+>`)
	without := re.ReplaceAllString(value, " ")
	decoded := decodeHTML(without)
	fields := strings.Fields(decoded)
	return strings.Join(fields, " ")
}

// extractTitle devolve o conteúdo de <title>, sem o sufixo " - Google Drive" e já
// decodificado; se o título faltar ou ficar vazio, usa o fallback recebido.
func extractTitle(html, fallback string) string {
	re := regexp.MustCompile(`(?is)<title>\s*(.*?)\s*(?:-\s*Google Drive)?\s*</title>`)
	m := re.FindStringSubmatch(html)
	if len(m) > 1 {
		title := decodeHTML(strings.TrimSpace(m[1]))
		if title != "" {
			return title
		}
	}
	return fallback
}

// ExtractDriveIVD lê o bloco window['_DRIVE_ivd'] = '...' do HTML, decodifica as sequências
// de escape de JS e troca \= por =; devolve nil quando o bloco não aparece ou não fecha.
func (p GDriveProvider) ExtractDriveIVD(html string) *string {
	marker := "window['_DRIVE_ivd'] = '"
	pos := strings.Index(html, marker)
	if pos < 0 {
		return nil
	}
	start := pos + len(marker)
	end := strings.Index(html[start:], "';")
	if end < 0 {
		return nil
	}
	raw := html[start : start+end]
	decoded := decodeJSString(raw)
	decoded = strings.ReplaceAll(decoded, "\\=", "=")
	return &decoded
}

// decodeJSString percorre o texto como uma string de JavaScript e desfaz os escapes: \xNN,
// \uNNNN, as aspas, barra, n/r/t e barras antes de outros caracteres (que ficam com a barra);
// um par que não casa com o esperado é mantido como veio.
func decodeJSString(value string) string {
	var b strings.Builder
	runes := []rune(value)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if ch != '\\' {
			b.WriteRune(ch)
			continue
		}
		if i+1 >= len(runes) {
			b.WriteRune('\\')
			break
		}
		next := runes[i+1]
		i++
		if next == 'x' || next == 'u' {
			width := 2
			if next == 'u' {
				width = 4
			}
			decoded, consumed, ok := decodeJSRuneEscape(runes, i, width)
			if ok {
				b.WriteRune(decoded)
				i += consumed
			}
			continue
		}
		if decoded, ok := decodeJSSimpleEscape(next); ok {
			b.WriteString(decoded)
		} else {
			b.WriteRune('\\')
			b.WriteRune(next)
		}
	}
	return b.String()
}

// decodeJSRuneEscape lê width dígitos hexadecimais a partir de start (o primeiro pode estar
// em start) e devolve o rune e quantos dígitos consumir; ok=false quando faltam runes ou o
// hexadecimal é inválido, e nesse caso nada deve ser escrito pelo chamador.
func decodeJSRuneEscape(runes []rune, start, width int) (rune, int, bool) {
	if start+width > len(runes) {
		return 0, 0, false
	}
	hex := string(runes[start : start+width])
	var v int
	format := "%02x"
	if width == 4 {
		format = "%04x"
	}
	if _, err := fmt.Sscanf(hex, format, &v); err != nil {
		return 0, 0, false
	}
	return rune(v), width, true
}

// decodeJSSimpleEscape traduz os escapes de um caractere que o decoder do Drive usa
// (barra, aspas, apóstrofo, n, r, t); qualquer outro caractere devolve ok=false para manter
// a barra original.
func decodeJSSimpleEscape(next rune) (string, bool) {
	switch next {
	case '/':
		return "/", true
	case '\\':
		return "\\", true
	case '"':
		return "\"", true
	case '\'':
		return "'", true
	case 'n':
		return "\n", true
	case 'r':
		return "\r", true
	case 't':
		return "\t", true
	default:
		return "", false
	}
}

// ExtractConfirmDownloadURL lê a URL do formulário download-form e acrescenta os campos
// ocultos (name/value) como parâmetros de consulta, que é o que o Drive espera para liberar
// arquivos grandes; devolve nil se o formulário não existir.
func (p GDriveProvider) ExtractConfirmDownloadURL(html string) *string {
	re := regexp.MustCompile(`id="download-form"[^>]*action="([^"]+)"`)
	m := re.FindStringSubmatch(html)
	if len(m) < 2 {
		return nil
	}
	parsed, err := regexp.Compile(`type="hidden"\s+name="([^"]+)"\s+value="([^"]*)"`)
	if err != nil {
		return nil
	}
	base := m[1]
	// Append hidden inputs as query
	for _, cap := range parsed.FindAllStringSubmatch(html, -1) {
		name := cap[1]
		value := decodeHTML(cap[2])
		if strings.Contains(base, "?") {
			base += "&" + name + "=" + value
		} else {
			base += "?" + name + "=" + value
		}
	}
	return &base
}

// ExtractWarningPageMetadata lê o nome do arquivo no bloco uc-name-size e, no aviso de
// "too large", o tamanho entre parênteses com unidade K/M/G/T/B; o nome cai no fallbackID e o
// tamanho em 0 quando os padrões não aparecem.
func (p GDriveProvider) ExtractWarningPageMetadata(html, fallbackID string) (string, uint64) {
	filename := fallbackID
	re := regexp.MustCompile(`(?is)<span[^>]*class="uc-name-size"[^>]*>\s*<a [^>]+>([^<]+)</a>`)
	if m := re.FindStringSubmatch(html); len(m) > 1 {
		decoded := decodeHTML(strings.TrimSpace(m[1]))
		if decoded != "" {
			filename = decoded
		}
	}
	size := uint64(0)
	reSize := regexp.MustCompile(`(?is)\(([0-9]+(?:\.[0-9]+)?)\s*([KMGT]?B?)\).*?too large`)
	if m := reSize.FindStringSubmatch(html); len(m) > 1 {
		var num float64
		fmt.Sscanf(m[1], "%f", &num)
		unit := strings.ToUpper(m[2])
		var mult float64 = 1
		switch unit {
		case "KB", "K":
			mult = 1024
		case "MB", "M":
			mult = 1024 * 1024
		case "GB", "G":
			mult = 1024 * 1024 * 1024
		case "TB", "T":
			mult = 1024 * 1024 * 1024 * 1024
		}
		size = uint64(num * mult)
	}
	return filename, size
}
