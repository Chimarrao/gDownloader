package engine

import (
	"strings"
	"time"

	"gdownloader-go/internal/providers/sites"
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

// applyFailure grava no item a decisão de decideFailure: estado, mensagem,
// tipo de erro, contador de tentativas, dados de captcha e horário de retry,
// e devolve o evento, se o agendador deve rodar e a espera até a próxima volta.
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

// decideFailure classifica a mensagem de falha no espírito do Rust: Tor
// aguardando, rate limit, captcha, permanente, disco cheio, conexão, temporária
// com tentativas sobrando ou erro final; o Tor nunca é ligado aqui.
func decideFailure(message string, attempt, maxRetries uint32) failureDecision {
	if strings.Contains(message, "Aguardando Tor") {
		return failureDecision{status: "pending", kind: "tor_required", message: message}
	}
	if strings.HasPrefix(message, "RATE_LIMIT:") {
		return rateLimitDecision(message)
	}
	if strings.HasPrefix(message, "CAPTCHA_REQUIRED:") {
		return captchaDecision(message)
	}
	if page, ok := sites.SendNowManualVerification(message); ok {
		return manualVerificationDecision(page)
	}
	if bandwidthLimit.MatchString(message) {
		return bandwidthDecision(attempt)
	}
	if isPermanentFailure(message) {
		return failureDecision{status: "error", kind: permanentKind(message), message: message}
	}
	if isDiskFull(message) {
		return failureDecision{status: "disk_full", kind: "disk_full", message: message}
	}
	if isConnectionFailure(message) {
		return connectionFailureDecision(attempt)
	}
	if attempt < maxRetries {
		return temporaryRetryDecision(message, attempt)
	}
	return failureDecision{status: "error", kind: "temporary", message: message}
}

// rateLimitDecision monta o estado rate_limited com o retryAfter em segundos
// lido do prefixo, a mensagem humana original e o contador de tentativas
// incrementado.
func rateLimitDecision(message string) failureDecision {
	secs, human := splitRateLimit(message)
	return failureDecision{
		status:         "rate_limited",
		kind:           "rate_limit",
		message:        human + ". Retry automático agendado.",
		retryAfter:     time.Duration(secs) * time.Second,
		incrementRetry: true,
	}
}

// captchaDecision converte CAPTCHA_REQUIRED:tipo:site:página em estado
// waiting_captcha com o texto fixo "Aguardando o captcha" e os dados para a UI.
func captchaDecision(message string) failureDecision {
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

// manualVerificationDecision é o pedido de uma confirmação humana na página do host (o Send.now,
// atrás do Cloudflare, às vezes exige). Não há token de captcha: o item espera até a pessoa
// concluir a página e pedir uma nova tentativa.
func manualVerificationDecision(page string) failureDecision {
	return failureDecision{
		status:         "waiting_captcha",
		kind:           "captcha",
		message:        "Send.now requer confirmação na página do host antes de liberar este download. Conclua a verificação na janela aberta e tente novamente.",
		captchaType:    "manual",
		captchaPageURL: page,
	}
}

// connectionFailureDecision agenda a volta para pending com espera crescente
// de (2+attempt) segundos, limitada a 15, sem gastar o orçamento de retries.
func connectionFailureDecision(attempt uint32) failureDecision {
	delay := time.Duration(min(uint32(2)+attempt, 15)) * time.Second
	return failureDecision{
		status:     "pending",
		kind:       "network",
		message:    "Conexão perdida — aguardando a rede voltar para retomar do ponto onde parou…",
		retryAfter: delay,
	}
}

// temporaryRetryDecision agenda nova tentativa pendente em (attempt+1)s, ou
// (attempt+1) minutos quando a mensagem cita 429/too many requests, e conta
// a tentativa no orçamento.
func temporaryRetryDecision(message string, attempt uint32) failureDecision {
	delay := time.Duration(attempt+1) * time.Second
	lower := strings.ToLower(message)
	if strings.Contains(lower, "429") || strings.Contains(lower, "too many requests") {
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

// splitRateLimit interpreta o sufixo segundos:mensagem de RATE_LIMIT:,
// usando 3600 segundos quando o número é inválido e mantendo a mensagem
// original quando não há texto humano depois dos segundos.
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

// splitCaptcha divide CAPTCHA_REQUIRED em até três partes (tipo, site,
// página), preenchendo os ausentes com "recaptcha2", "" e "".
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

// isPermanentFailure reconhece prefixos que não devem ser retentados
// (PREMIUM_REQUIRED, REMOVED, UNSUPPORTED) e mensagens conhecidas de arquivo
// removido ou login exigido, em português ou inglês.
func isPermanentFailure(message string) bool {
	if strings.HasPrefix(message, "PREMIUM_REQUIRED:") || strings.HasPrefix(message, "REMOVED:") || strings.HasPrefix(message, "UNSUPPORTED:") {
		return true
	}
	if sites.IsYouTubePermanentMessage(message) {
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

// permanentKind classifica a falha permanente para a interface como premium
// (PREMIUM_REQUIRED ou "premium"), removed (REMOVED ou "remov..."), authentication
// (sign in to confirm) ou permanent para os demais casos.
func permanentKind(message string) string {
	if strings.HasPrefix(message, "PREMIUM_REQUIRED:") || strings.Contains(strings.ToLower(message), "premium") {
		return "premium"
	}
	if sites.IsYouTubeAuthMessage(message) {
		return "authentication"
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

// isConnectionFailure detecta mensagens de queda ou recusa de conexão/rede que
// devem aguardar a rede voltar em vez de consumir tentativas do arquivo.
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

// parseUint soma os dígitos ASCII de raw em base 10 e devolve errNotNumber no
// primeiro caractere fora de '0'..'9'; string vazia resulta em 0, nil.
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

// Error informa que o texto passado a parseUint não contém apenas dígitos.
func (errNumber) Error() string { return "não é número" }
