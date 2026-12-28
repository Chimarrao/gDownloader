package engine

import (
	"fmt"
	"strings"

	"gdownloader-go/internal/providers/sites"
)

// networkMaxRetries é quantas quedas de conexão seguidas o motor aguarda sem gastar as tentativas do
// arquivo. Passando disso, a falha vira uma falha comum.
const networkMaxRetries = 60

// retryPolicy é a espera e os textos de uma falha que vai ser tentada de novo.
type retryPolicy struct {
	delaySecs    uint64
	waitMessage  string // o que a lista mostra enquanto espera
	finalMessage string // o que a lista mostra se as tentativas acabarem
}

// classifyRetryPolicy escolhe quanto esperar e o que dizer, como o Rust fazia: prazo informado no
// texto, cooldown do provider (cota grátis), 429, 403 ou falha temporária com backoff curto.
func classifyRetryPolicy(provider, message string, attempt uint32) retryPolicy {
	pretty := prettifyDownloadError(message)
	lower := strings.ToLower(message)
	if strings.EqualFold(provider, "send.now") && strings.Contains(lower, "send.now não retornou o link temporário") {
		return retryPolicy{300, "Send.now está limitando a geração do link temporário. Vamos aguardar 5 minutos antes de revalidar.", pretty}
	}
	if wait, ok := extractWaitSeconds(message); ok {
		return retryPolicy{wait, hostWaitMessage(wait), pretty}
	}
	if cooldown := sites.FreeCooldownSecs(provider); cooldown > 0 && mentionsQuota(lower) {
		return retryPolicy{cooldown, pretty + " Vamos revalidar automaticamente quando o cooldown provável do host expirar.", pretty}
	}
	if strings.Contains(lower, "429") || strings.Contains(lower, "too many requests") {
		return retryPolicy{60 * (uint64(attempt) + 1), "O provedor limitou temporariamente as requisições. Vamos tentar novamente em breve.", pretty}
	}
	if strings.Contains(lower, "403") || strings.Contains(lower, "forbidden") {
		return retryPolicy{30 * (uint64(attempt) + 1), "O servidor bloqueou temporariamente este download. Vamos tentar novamente em breve.", pretty}
	}
	return retryPolicy{
		uint64(attempt) + 1,
		fmt.Sprintf("Falha temporária na tentativa %d. Vamos tentar novamente automaticamente.", attempt+1),
		pretty,
	}
}

// hostWaitMessage descreve a espera que o host informou ("2h 05m", "3m 10s", "45s").
func hostWaitMessage(secs uint64) string {
	switch {
	case secs >= 3600:
		return fmt.Sprintf("O host informou uma espera de %dh %02dm. Vamos tentar novamente automaticamente.", secs/3600, (secs%3600)/60)
	case secs >= 60:
		return fmt.Sprintf("O host informou uma espera de %dm %02ds. Vamos tentar novamente automaticamente.", secs/60, secs%60)
	}
	return fmt.Sprintf("O host informou uma espera de %ds. Vamos tentar novamente automaticamente.", secs)
}

// mentionsQuota diz se o texto (em minúsculas) fala de slot grátis, limite, download simultâneo ou cota.
func mentionsQuota(lower string) bool {
	for _, marker := range []string{"slot gratuito", "free slot", "limite", "download simult", "outro download", "traffic", "quota"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// finalErrorKind classifica um erro que acabou o orçamento de tentativas (corrompido, removido,
// premium, disco, rede...) para a interface.
func finalErrorKind(message string) string {
	lower := strings.ToLower(message)
	switch {
	case strings.HasPrefix(message, "PREMIUM_REQUIRED:") || strings.Contains(lower, "premium"):
		return "premium"
	case strings.HasPrefix(message, "REMOVED:"):
		return "removed"
	case sites.IsYouTubeAuthMessage(message):
		return "authentication"
	case isConnectionFailure(message):
		return "network"
	case strings.Contains(lower, "corromp") || strings.Contains(lower, "integridade") || strings.Contains(lower, "hash") || strings.Contains(lower, "assinatura"):
		return "integrity"
	case strings.Contains(lower, "não localizado") || strings.Contains(lower, "nao localizado") || strings.Contains(lower, "not found") ||
		strings.Contains(lower, "file was deleted") || strings.Contains(lower, "file has been removed") || strings.Contains(lower, "arquivo removido"):
		return "removed"
	}
	return "temporary"
}
