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
	decision := decideFailureFor(current.Provider, message, current.RetryCount, current.MaxRetries)
	if decision.kind == "network" {
		current.NetworkRetries++
		if current.NetworkRetries > networkMaxRetries {
			decision = decideFailureBudget(current.Provider, message, current.RetryCount, current.MaxRetries)
		}
	}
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

// decideFailure é decideFailureFor sem saber o provider (usado por quem só tem a mensagem).
func decideFailure(message string, attempt, maxRetries uint32) failureDecision {
	return decideFailureFor("", message, attempt, maxRetries)
}

// decideFailureFor classifica a mensagem de falha no espírito do Rust: Tor aguardando, rate limit,
// captcha, permanente, disco cheio, queda de conexão, limite do host em texto, temporária com
// tentativas sobrando ou erro final; o Tor nunca é ligado aqui.
func decideFailureFor(provider, message string, attempt, maxRetries uint32) failureDecision {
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
		return failureDecision{status: "error", kind: permanentKind(message), message: prettifyDownloadError(message)}
	}
	if isDiskFull(message) {
		return failureDecision{status: "disk_full", kind: "disk_full", message: message}
	}
	if isConnectionFailure(message) {
		return connectionFailureDecision(attempt)
	}
	return decideFailureBudget(provider, message, attempt, maxRetries)
}

// decideFailureBudget decide o que fazer com uma falha comum (nem permanente, nem captcha, nem
// queda de rede): limite do host dito em texto, espera informada, cooldown do provider, 429/403
// ou falha temporária, enquanto sobram tentativas; sem tentativas, o erro final.
func decideFailureBudget(provider, message string, attempt, maxRetries uint32) failureDecision {
	policy := classifyRetryPolicy(provider, message, attempt)
	if isHostRateLimit(provider, message) {
		kind := "rate_limit"
		if _, serverWait := extractWaitSeconds(message); serverWait {
			kind = "rate_limit_server"
		}
		return failureDecision{
			status: "rate_limited", kind: kind, message: policy.waitMessage,
			retryAfter: time.Duration(policy.delaySecs) * time.Second, incrementRetry: true,
		}
	}
	if attempt < maxRetries {
		return failureDecision{
			status: "pending", kind: "temporary", message: policy.waitMessage,
			retryAfter: time.Duration(policy.delaySecs) * time.Second, incrementRetry: true,
		}
	}
	return failureDecision{status: "error", kind: finalErrorKind(message), message: policy.finalMessage}
}

// rateLimitDecision monta o estado rate_limited com o retryAfter em segundos
// lido do prefixo, a mensagem humana original e o contador de tentativas
// incrementado.
func rateLimitDecision(message string) failureDecision {
	secs, human := splitRateLimit(message)
	return failureDecision{
		status:         "rate_limited",
		kind:           "rate_limit_server",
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
