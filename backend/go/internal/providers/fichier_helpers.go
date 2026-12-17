package providers

import (
	"fmt"
	"regexp"
	"strings"
)

// fichierExtractBetween recorta o trecho entre dois marcadores HTML, descartando espaços nas pontas e devolvendo nil quando algum deles falta.
func fichierExtractBetween(haystack, start, end string) *string {
	startIdx := strings.Index(haystack, start)
	if startIdx < 0 {
		return nil
	}
	startIdx += len(start)
	rest := haystack[startIdx:]
	endIdx := strings.Index(rest, end)
	if endIdx < 0 {
		return nil
	}
	v := strings.TrimSpace(rest[:endIdx])
	return &v
}

// fichierDecodeBasicHTMLEntities troca as entidades HTML mais comuns usadas pelo site (amp, quot, apóstrofo, lt, gt e nbsp) pelos caracteres reais correspondentes.
func fichierDecodeBasicHTMLEntities(value string) string {
	replacer := strings.NewReplacer(
		"&amp;", "&",
		"&quot;", "\"",
		"&#039;", "'",
		"&lt;", "<",
		"&gt;", ">",
		"&nbsp;", " ",
	)
	return replacer.Replace(value)
}

// fichierHTMLToText remove todas as tags HTML, decodifica entidades básicas e junta os campos restantes com um único espaço para normalizar nomes de arquivo e pasta.
func fichierHTMLToText(value string) string {
	re := regexp.MustCompile(`(?is)<[^>]*>`)
	without := re.ReplaceAllString(value, "")
	decoded := fichierDecodeBasicHTMLEntities(without)
	fields := strings.Fields(decoded)
	return strings.Join(fields, " ")
}

// fichierParseHumanSize converte textos como "1,5 GB" ou "700 MB" em bytes, aceitando vírgula decimal e unidades B, KB, MB, GB e TB com base 1024; entradas vazias ou inválidas viram zero.
func fichierParseHumanSize(value string) uint64 {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0
	}
	parts := strings.Fields(trimmed)
	if len(parts) == 0 {
		return 0
	}
	numStr := strings.ReplaceAll(parts[0], ",", ".")
	var num float64
	fmt.Sscanf(numStr, "%f", &num)
	unit := ""
	if len(parts) > 1 {
		unit = strings.ToUpper(parts[1])
	}
	var mult float64 = 1
	switch unit {
	case "B":
		mult = 1
	case "KB":
		mult = 1024
	case "MB":
		mult = 1024 * 1024
	case "GB":
		mult = 1024 * 1024 * 1024
	case "TB":
		mult = 1024 * 1024 * 1024 * 1024
	}
	return uint64(num * mult)
}

// fichierLeadingDigits percorre o início do texto e devolve apenas a sequência contínua de dígitos ASCII, parando no primeiro caractere diferente.
func fichierLeadingDigits(value string) string {
	var digits strings.Builder
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			break
		}
		digits.WriteRune(ch)
	}
	return digits.String()
}

// fichierExtractScriptWaitSeconds localiza a atribuição "var ct = " usada pelo script do 1Fichier e converte os dígitos imediatamente seguintes no total de segundos.
func fichierExtractScriptWaitSeconds(html string) *uint64 {
	marker := "var ct = "
	pos := strings.Index(html, marker)
	if pos < 0 {
		return nil
	}
	digits := fichierLeadingDigits(html[pos+len(marker):])
	if digits == "" {
		return nil
	}
	var v uint64
	fmt.Sscanf(digits, "%d", &v)
	return &v
}

// fichierExtractWordWaitSeconds procura a frase "wait N" em minúsculas, lê os dígitos e interpreta o sufixo hour, minute ou second para devolver o tempo em segundos.
func fichierExtractWordWaitSeconds(html string) *uint64 {
	lower := strings.ToLower(html)
	pos := strings.Index(lower, "wait ")
	if pos < 0 {
		return nil
	}
	rest := lower[pos+5:]
	var digits strings.Builder
	for _, ch := range rest {
		if ch >= '0' && ch <= '9' {
			digits.WriteRune(ch)
		} else if digits.Len() > 0 {
			break
		}
	}
	if digits.Len() == 0 {
		return nil
	}
	var n uint64
	fmt.Sscanf(digits.String(), "%d", &n)
	after := strings.TrimSpace(rest[digits.Len():])
	if strings.HasPrefix(after, "hour") {
		v := n * 3600
		return &v
	}
	if strings.HasPrefix(after, "minute") {
		v := n * 60
		return &v
	}
	if strings.HasPrefix(after, "second") {
		return &n
	}
	return nil
}

// fichierIsPlausibleDirectLink rejeita links que apontam para hosts de imagens, redes sociais ou páginas institucionais do 1Fichier e exige um caminho ou parâmetro de consulta no endereço.
func fichierIsPlausibleDirectLink(href string) bool {
	lower := strings.ToLower(href)
	badHosts := []string{"img.1fichier.com", "twitter.com", "facebook.com", "dstorage.fr"}
	for _, h := range badHosts {
		if strings.Contains(lower, h) {
			return false
		}
	}
	badPaths := []string{"/login", "/register", "/hlp", "/tarifs", "/cgu", "/abus", "/network", "/contact", "/revendeurs", "/api", "/console"}
	for _, p := range badPaths {
		if strings.Contains(lower, p) {
			return false
		}
	}
	badExt := []string{".ico", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".css", ".js", ".html"}
	pathOnly := strings.Split(strings.Split(lower, "?")[0], "#")[0]
	for _, ext := range badExt {
		if strings.HasSuffix(pathOnly, ext) {
			return false
		}
	}
	rest := lower
	if idx := strings.Index(lower, "://"); idx >= 0 {
		rest = lower[idx+3:]
	}
	hasPath := false
	if idx := strings.Index(rest, "/"); idx >= 0 {
		path := strings.Trim(rest[idx:], "/")
		hasPath = path != ""
	}
	return hasPath || strings.Contains(rest, "?")
}
