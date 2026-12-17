package links

import (
	"net/url"
	"regexp"
	"strings"
)

// urlRegex reconhece URLs http(s) em texto puro: vai de "http://" ou
// "https://" até o primeiro espaço, aspas, <, > ou barra invertida. A
// pontuação final (parêntese do texto, ponto, vírgula...) é removida depois
// por extractLinksFromText.
var urlRegex = regexp.MustCompile(`https?://[^\s"'<>\\]+`)

// extractPlainLinks tenta ler o container como texto puro: se achar pelo
// menos uma URL suportada, devolve a lista (deduplicada); se não achar nada,
// devolve nil para o handler tentar o serviço remoto. Não valida UTF-8: Go
// aceita qualquer byte em string.
func extractPlainLinks(bytes_ []byte) *[]ImportedContainerLink {
	text := string(bytes_)
	links := extractLinksFromText(text)
	if len(links) == 0 {
		return nil
	}
	return &links
}

// extractLinksFromText varre o texto com urlRegex, tira a pontuação que
// costuma colar no fim de uma URL no texto (")],;,."), monta os itens com
// nome de arquivo derivado da URL e mantém só http(s). Devolve a lista já sem
// repetidas (mesma URL). O resultado é nil quando não há URL.
func extractLinksFromText(text string) []ImportedContainerLink {
	matches := urlRegex.FindAllString(text, -1)
	var out []ImportedContainerLink
	for _, raw := range matches {
		cleaned := strings.TrimRight(raw, ")],;,.")
		item := linkFromURL(cleaned)
		if isSupportedURL(item.URL) {
			out = append(out, item)
		}
	}
	return dedupeLinks(out)
}

// dedupeLinks remove URLs repetidas mantendo a primeira ocorrência e a
// ordem original. Usa um mapa de já vistos; o retorno é nil para lista vazia.
func dedupeLinks(links []ImportedContainerLink) []ImportedContainerLink {
	seen := map[string]bool{}
	var out []ImportedContainerLink
	for _, l := range links {
		if !seen[l.URL] {
			seen[l.URL] = true
			out = append(out, l)
		}
	}
	return out
}

// isSupportedURL diz se a string começa com http:// ou https://; links ftp,
// magnet ou javascript não entram na importação de container.
func isSupportedURL(raw string) bool {
	return strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://")
}

// linkFromURL monta o item de link a partir da URL, com o nome do arquivo
// tirado do último segmento do caminho e tamanho zero (o texto puro não traz
// tamanho).
func linkFromURL(raw string) ImportedContainerLink {
	return ImportedContainerLink{URL: raw, Filename: filenameFromURL(raw), Size: 0}
}

// filenameFromURL pega o último segmento não vazio do caminho da URL e
// decodifica %XX (QueryUnescape) para usar como nome de arquivo sugerido.
// Sem segmento utilizável (ou URL inválida, ou nome em branco) devolve
// "arquivo". Query string e fragmento são ignorados.
func filenameFromURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "arquivo"
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	var last string
	for _, s := range segments {
		if s != "" {
			last = s
		}
	}
	if last == "" {
		return "arquivo"
	}
	decoded, err := url.QueryUnescape(last)
	if err == nil {
		last = decoded
	}
	last = strings.TrimSpace(last)
	if last == "" {
		return "arquivo"
	}
	return last
}
