package engine

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gdownloader-go/internal/providers/sites"
)

// Padrões de espera que o host escreve no texto do erro ("aguarde 2 horas e 5 minutos").
var (
	waitHours   = regexp.MustCompile(`(\d+)\s*(?:hora|horas|hour|hours)`)
	waitMinutes = regexp.MustCompile(`(\d+)\s*(?:minuto|minutos|minute|minutes)`)
	waitSeconds = regexp.MustCompile(`(\d+)\s*(?:segundo|segundos|second|seconds)`)
	waitBare    = regexp.MustCompile(`(?:wait|aguarde|try again in)\s*(\d+)`)
)

// extractWaitSeconds lê de um texto a espera que o host informou: soma horas, minutos e segundos
// escritos por extenso, ou aceita "wait 30" / "aguarde 30" (segundos). false quando não há espera.
func extractWaitSeconds(text string) (uint64, bool) {
	lower := strings.ToLower(text)
	var total uint64
	matched := false
	for _, rule := range []struct {
		pattern *regexp.Regexp
		unit    uint64
	}{{waitHours, 3600}, {waitMinutes, 60}, {waitSeconds, 1}} {
		for _, match := range rule.pattern.FindAllStringSubmatch(lower, -1) {
			value, _ := strconv.ParseUint(match[1], 10, 64)
			total += value * rule.unit
			matched = true
		}
	}
	if matched && total > 0 {
		return total, true
	}
	if match := waitBare.FindStringSubmatch(lower); match != nil {
		value, err := strconv.ParseUint(match[1], 10, 64)
		return value, err == nil
	}
	return 0, false
}

// prettifyDownloadError troca a mensagem técnica de uma falha por um texto que a pessoa entende:
// tira os prefixos PREMIUM_REQUIRED:/REMOVED:/UNSUPPORTED: e explica 416, 400, 403 e 429. É o que a
// interface mostra no item que falhou.
func prettifyDownloadError(message string) string {
	if text, ok := prettyPremium(message); ok {
		return text
	}
	for _, prefix := range []string{"REMOVED:", "UNSUPPORTED:"} {
		if text, ok := prettyPrefixed(message, prefix); ok {
			return text
		}
	}
	if sites.IsYouTubeAuthMessage(message) {
		return sites.YouTubeAuthMessage
	}
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "416") || strings.Contains(lower, "range not satisfiable"):
		return "O servidor rejeitou a retomada do arquivo parcial. Use Reiniciar para baixar do zero."
	case strings.Contains(lower, "400 bad request"):
		return "O servidor rejeitou a requisição atual. Se houver arquivo parcial, use Reiniciar para baixar do zero."
	case strings.Contains(lower, "403") || strings.Contains(lower, "forbidden"):
		return "O servidor bloqueou o download neste momento. Tente novamente em alguns minutos."
	case strings.Contains(lower, "429") || strings.Contains(lower, "too many requests"):
		return "O provedor aplicou limite temporário de requisições. Aguarde um pouco e tente novamente."
	}
	return message
}

// prettyPremium lê PREMIUM_REQUIRED:<site>:<detalhe> e devolve "<site>: <detalhe>".
func prettyPremium(message string) (string, bool) {
	payload, found := strings.CutPrefix(message, "PREMIUM_REQUIRED:")
	if !found {
		return "", false
	}
	site, detail, _ := strings.Cut(payload, ":")
	detail = strings.TrimSpace(detail)
	if detail == "" {
		detail = "este arquivo exige conta premium"
	}
	return fmt.Sprintf("%s: %s", strings.TrimSpace(site), detail), true
}

// prettyPrefixed lê <PREFIXO><site>:<detalhe> e devolve só o detalhe (ou o site, se não há detalhe).
func prettyPrefixed(message, prefix string) (string, bool) {
	payload, found := strings.CutPrefix(message, prefix)
	if !found {
		return "", false
	}
	first, detail, _ := strings.Cut(payload, ":")
	if detail = strings.TrimSpace(detail); detail != "" {
		return detail, true
	}
	return strings.TrimSpace(first), true
}

// isHostRateLimit diz se a mensagem é um limite imposto pelo host: o prefixo RATE_LIMIT:, um HTTP 429
// ou, no Send.now, a falha em gerar o link temporário (o host responde 200 sem o link e depois 429).
func isHostRateLimit(provider, message string) bool {
	if strings.HasPrefix(message, "RATE_LIMIT:") {
		return true
	}
	lower := strings.ToLower(message)
	return strings.Contains(lower, "too many requests") || strings.Contains(lower, "http 429") ||
		strings.Contains(lower, "servidor respondeu 429") ||
		(strings.EqualFold(provider, "send.now") && strings.Contains(lower, "send.now não retornou o link temporário"))
}

// PrettifyError é prettifyDownloadError para quem está fora do motor (as rotas de /file-info mostram o
// mesmo texto legível que a fila).
func PrettifyError(message string) string {
	return prettifyDownloadError(message)
}
