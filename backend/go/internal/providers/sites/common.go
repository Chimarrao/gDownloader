package sites

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Portado de backend/src/providers/mod.rs — helpers compartilhados

// DefaultUserAgent é o User-Agent padrão das requisições aos hosts; imita o Chrome no macOS
// porque vários sites bloqueiam clientes com cara de robô.
const DefaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136 Safari/537.36"

// DefaultAcceptLanguage pede português do Brasil com inglês como reserva, para os hosts que
// escolhem a página pelo idioma do cabeçalho.
const DefaultAcceptLanguage = "pt-BR,pt;q=0.9,en;q=0.8"

// SanitizeFilename troca os caracteres proibidos em nome de arquivo (/ \ : * ? " < > |)
// por underscore e usa o fallback quando o nome vem vazio.
func SanitizeFilename(name, fallback string) string {
	trimmed := strings.TrimSpace(name)
	candidate := trimmed
	if candidate == "" {
		candidate = fallback
	}
	var b strings.Builder
	for _, ch := range candidate {
		switch ch {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			b.WriteRune('_')
		default:
			b.WriteRune(ch)
		}
	}
	return strings.TrimSpace(b.String())
}

// ParseHumanSize converte textos como "1,5 GB" em bytes: aceita vírgula decimal,
// procura o primeiro número com unidade B/KB/MB/GB/TB em base 1024 e devolve 0 sem casamento.
func ParseHumanSize(value string) uint64 {
	normalized := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(value), ",", "."))
	re := regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*(B|KB|MB|GB|TB)`)
	m := re.FindStringSubmatch(normalized)
	if len(m) < 3 {
		return 0
	}
	num, _ := strconv.ParseFloat(m[1], 64)
	var mult float64
	switch m[2] {
	case "KB":
		mult = 1024
	case "MB":
		mult = 1024 * 1024
	case "GB":
		mult = 1024 * 1024 * 1024
	case "TB":
		mult = 1024 * 1024 * 1024 * 1024
	default:
		mult = 1
	}
	return uint64(num * mult)
}

// ParseURL faz url.Parse ignorando o fragmento (#...), porque os hosts usam o fragmento
// para guardar índice ou hash; URL inválida devolve nil.
func ParseURL(raw string) *url.URL {
	clean := strings.Split(raw, "#")[0]
	u, err := url.Parse(clean)
	if err != nil {
		return nil
	}
	return u
}

// HostMatches compara só o hostname (em minúsculas) da URL com a lista exata de hosts
// aceitos, sem olhar caminho nem esquema.
func HostMatches(raw string, hosts []string) bool {
	u := ParseURL(raw)
	if u == nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range hosts {
		if host == h {
			return true
		}
	}
	return false
}

// PathSegments devolve os segmentos não vazios do caminho da URL, já sem as barras das pontas.
func PathSegments(raw string) []string {
	u := ParseURL(raw)
	if u == nil {
		return nil
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ExtractWaitSecondsFromText soma horas, minutos e segundos citados no texto em português ou
// inglês; se não achar nada, tenta o padrão "wait/aguarde N" que conta segundos e devolve nil
// quando não há espera reconhecível.
func ExtractWaitSecondsFromText(value string) *uint64 {
	lower := strings.ToLower(value)
	patterns := []struct {
		re  string
		mul uint64
	}{
		{`(\d+)\s*(?:hora|horas|hour|hours)`, 3600},
		{`(\d+)\s*(?:minuto|minutos|minute|minutes)`, 60},
		{`(\d+)\s*(?:segundo|segundos|second|seconds)`, 1},
	}
	var total uint64
	matched := false
	for _, p := range patterns {
		re := regexp.MustCompile(p.re)
		for _, m := range re.FindAllStringSubmatch(lower, -1) {
			var n uint64
			if _, err := fmt.Sscanf(m[1], "%d", &n); err == nil {
				total += n * p.mul
				matched = true
			}
		}
	}
	if matched && total > 0 {
		return &total
	}
	if re := regexp.MustCompile(`(?:wait|aguarde|try again in)\s*(\d+)`); re != nil {
		if m := re.FindStringSubmatch(lower); len(m) > 1 {
			var n uint64
			if _, err := fmt.Sscanf(m[1], "%d", &n); err == nil {
				return &n
			}
		}
	}
	return nil
}

// safeDiskName deixa o nome seguro para o disco: troca caracteres proibidos e recusa "." e "..".
func safeDiskName(name, fallback string) string {
	safe := SanitizeFilename(name, fallback)
	if safe == "" || safe == "." || safe == ".." {
		return fallback
	}
	return safe
}

// baseURL escolhe o servidor de um site: o override dos testes, depois a variável de ambiente
// (o e2e aponta o site para um servidor local) e por fim o endereço real. Sem barra no fim.
func baseURL(override, envVar, fallback string) string {
	for _, candidate := range []string{override, os.Getenv(envVar)} {
		if base := strings.TrimRight(strings.TrimSpace(candidate), "/"); base != "" {
			return base
		}
	}
	return fallback
}
