package clicknload

import (
	"encoding/base64"
	"regexp"
	"strings"
	"unicode/utf8"
)

// urlPattern encontra links http/https dentro de texto livre (mensagens do
// Click'n'Load podem vir com quebras de linha, aspas ou listas). Mesmo padrão
// do Rust: para no primeiro espaço, aspas, <, > ou barra invertida.
var urlPattern = regexp.MustCompile(`https?://[^\s"'<>\\]+`)

// extractURLsFromForm tira as URLs dos campos urls, url e crypted do
// formulário. O crypted pode ser base64 de uma lista (o JDownloader também
// manda o texto puro em alguns clientes), então ele entra das duas formas: o
// valor cru e o decodificado. A ordem é preservada e repetidas saem só uma vez.
func extractURLsFromForm(form clickForm) []string {
	sources := make([]string, 0, 4)
	for _, value := range []string{form.URLs, form.URL, form.Crypted} {
		if value != "" {
			sources = append(sources, value)
		}
	}
	if decoded, ok := decodeCrypted(form.Crypted); ok {
		sources = append(sources, decoded)
	}

	seen := make(map[string]bool)
	var urls []string
	for _, source := range sources {
		for _, found := range extractURLs(source) {
			if seen[found] {
				continue
			}
			seen[found] = true
			urls = append(urls, found)
		}
	}
	return urls
}

// decodeCrypted decodifica o campo crypted em base64 padrão. Devolve false
// se o campo estiver vazio, não for base64 válido ou não resultar em UTF-8
// (o Rust também rejeita bytes inválidos com String::from_utf8).
func decodeCrypted(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", false
	}
	bytes, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil || !utf8.Valid(bytes) {
		return "", false
	}
	return string(bytes), true
}

// extractURLs varre um texto e devolve os links encontrados, sem a pontuação
// de fim de frase que às vezes cola no link (parêntese, colchete, vírgula,
// ponto e vírgula e ponto final), igual ao trim_end_matches do Rust.
func extractURLs(value string) []string {
	matches := urlPattern.FindAllString(value, -1)
	urls := make([]string, 0, len(matches))
	for _, match := range matches {
		urls = append(urls, strings.TrimRight(match, ")],;."))
	}
	return urls
}
