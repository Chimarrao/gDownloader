package engine

import (
	"strings"
	"time"
)

// failureDecision diz o que fazer quando um download falha.
// retryAfter 0 significa que não há nova tentativa automática.
// O Tor não entra aqui: ligar o Tor continua sendo decisão do usuário.
type failureDecision struct {
	status         string
	kind           string
	message        string
	retryAfter     time.Duration
	incrementRetry bool
	captchaType    string
	captchaSiteKey string
	captchaPageURL string
}

// decideFailure classifica a mensagem no mesmo espírito do Rust:
// RATE_LIMIT espera o tempo informado, erro permanente não volta,
// queda de rede não gasta o orçamento de tentativas do arquivo.
func applyFailure(current *Item, message string) (*Event, bool, time.Duration) {
	decision := decideFailure(message, current.RetryCount, current.MaxRetries)
	current.Status = decision.status
	current.SpeedBps = 0
	current.EtaSecs = 0
	current.Error = &decision.message
	kind := decision.kind
	current.ErrorKind = &kind
	if decision.captchaType != "" {
		captchaType := decision.captchaType
		site := decision.captchaSiteKey
		page := decision.captchaPageURL
		current.CaptchaType = &captchaType
		current.CaptchaSiteKey = &site
		current.CaptchaPageURL = &page
	}
	if decision.incrementRetry {
		current.RetryCount++
	}
	var retryAt *uint64
	if decision.retryAfter > 0 {
		when := nowUnix() + uint64(decision.retryAfter/time.Second)
		current.RetryAt = &when
		retryAt = &when
	}
	event := newStatusChanged(current.ID, decision.status, &decision.message, retryAt)
	return &event, false, decision.retryAfter
}

// decideFailure (55 linhas) implementa decideFailure (55 linhas) no pacote engine, conforme o contrato de retry.go.
func decideFailure(message string, attempt, maxRetries uint32) failureDecision {
	if strings.Contains(message, "Aguardando Tor") {
		return failureDecision{status: "pending", kind: "tor_required", message: message}
	}
	if strings.HasPrefix(message, "RATE_LIMIT:") {
		secs, human := splitRateLimit(message)
		return failureDecision{
			status:         "rate_limited",
			kind:           "rate_limit",
			message:        human + ". Retry automático agendado.",
			retryAfter:     time.Duration(secs) * time.Second,
			incrementRetry: true,
		}
	}
	if strings.HasPrefix(message, "CAPTCHA_REQUIRED:") {
		kind, site, page := splitCaptcha(message)
		return failureDecision{
			status:         "waiting_captcha",
			kind:           "captcha",
			message:        "Aguardando o captcha",
			captchaType:    kind,
			captchaSiteKey: site,
			captchaPageURL: page,
		}
	}
	if isPermanentFailure(message) {
		return failureDecision{status: "error", kind: permanentKind(message), message: message}
	}
	if isDiskFull(message) {
		return failureDecision{status: "disk_full", kind: "disk_full", message: message}
	}
	if isConnectionFailure(message) {
		delay := time.Duration(min(uint32(2)+attempt, 15)) * time.Second
		return failureDecision{
			status:     "pending",
			kind:       "network",
			message:    "Conexão perdida — aguardando a rede voltar para retomar do ponto onde parou…",
			retryAfter: delay,
		}
	}
	if attempt < maxRetries {
		delay := time.Duration(attempt+1) * time.Second
		if strings.Contains(strings.ToLower(message), "429") || strings.Contains(strings.ToLower(message), "too many requests") {
			delay = time.Duration(60*(attempt+1)) * time.Second
		}
		return failureDecision{
			status:         "pending",
			kind:           "temporary",
			message:        "Falha temporária na tentativa. Vamos tentar novamente automaticamente.",
			retryAfter:     delay,
			incrementRetry: true,
		}
	}
	return failureDecision{status: "error", kind: "temporary", message: message}
}

// splitRateLimit (14 linhas) implementa splitRateLimit (14 linhas) no pacote engine, conforme o contrato de retry.go.
func splitRateLimit(message string) (uint64, string) {
	parts := strings.SplitN(strings.TrimPrefix(message, "RATE_LIMIT:"), ":", 2)
	var secs uint64 = 3600
	human := message
	if len(parts) > 0 {
		if n, err := parseUint(parts[0]); err == nil {
			secs = n
		}
	}
	if len(parts) > 1 && parts[1] != "" {
		human = parts[1]
	}
	return secs, human
}

// splitCaptcha (14 linhas) implementa splitCaptcha (14 linhas) no pacote engine, conforme o contrato de retry.go.
func splitCaptcha(message string) (string, string, string) {
	parts := strings.SplitN(strings.TrimPrefix(message, "CAPTCHA_REQUIRED:"), ":", 3)
	kind, site, page := "recaptcha2", "", ""
	if len(parts) > 0 && parts[0] != "" {
		kind = parts[0]
	}
	if len(parts) > 1 {
		site = parts[1]
	}
	if len(parts) > 2 {
		page = parts[2]
	}
	return kind, site, page
}

// isPermanentFailure (13 linhas) implementa isPermanentFailure (13 linhas) no pacote engine, conforme o contrato de retry.go.
func isPermanentFailure(message string) bool {
	if strings.HasPrefix(message, "PREMIUM_REQUIRED:") || strings.HasPrefix(message, "REMOVED:") || strings.HasPrefix(message, "UNSUPPORTED:") {
		return true
	}
	lower := strings.ToLower(message)
	return strings.Contains(lower, "arquivo não localizado") ||
		strings.Contains(lower, "arquivo nao localizado") ||
		strings.Contains(lower, "file not found") ||
		strings.Contains(lower, "file was deleted") ||
		strings.Contains(lower, "file has been removed") ||
		strings.Contains(lower, "arquivo removido") ||
		strings.Contains(lower, "sign in to confirm")
}

// permanentKind (12 linhas) implementa permanentKind (12 linhas) no pacote engine, conforme o contrato de retry.go.
func permanentKind(message string) string {
	if strings.HasPrefix(message, "PREMIUM_REQUIRED:") || strings.Contains(strings.ToLower(message), "premium") {
		return "premium"
	}
	if strings.HasPrefix(message, "REMOVED:") || strings.Contains(strings.ToLower(message), "remov") {
		return "removed"
	}
	if strings.Contains(strings.ToLower(message), "sign in to confirm") {
		return "authentication"
	}
	return "permanent"
}

func isDiskFull(message string) bool {
	lower := strings.ToLower(message)
	if strings.Contains(lower, "no space left") {
		return true
	}
	return strings.Contains(lower, "disco") && (strings.Contains(lower, "cheio") || strings.Contains(lower, "espaço") || strings.Contains(lower, "espaco"))
}

// isConnectionFailure (14 linhas) implementa isConnectionFailure (14 linhas) no pacote engine, conforme o contrato de retry.go.
func isConnectionFailure(message string) bool {
	lower := strings.ToLower(message)
	needles := []string{
		"connection reset", "connection refused", "connection closed",
		"timed out", "timeout", "no route to host", "network is unreachable",
		"broken pipe",
	}
	for _, needle := range needles {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// parseUint (10 linhas) implementa parseUint (10 linhas) no pacote engine, conforme o contrato de retry.go.
func parseUint(raw string) (uint64, error) {
	var n uint64
	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return 0, errNotNumber
		}
		n = n*10 + uint64(ch-'0')
	}
	return n, nil
}

var errNotNumber = errNumber{}

type errNumber struct{}

// Error implementa error no pacote engine, conforme o contrato de retry.go.
func (errNumber) Error() string { return "não é número" }
