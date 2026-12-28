package engine

import (
	"regexp"
	"strings"

	"gdownloader-go/internal/providers/sites"
)

// Este arquivo reconhece, pelo texto do erro, que tipo de falha aconteceu (permanente, disco cheio,
// queda de rede...). A decisão do que fazer com cada tipo está em retry.go e policy.go.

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
	if strings.HasPrefix(message, "RATE_LIMIT:") || strings.HasPrefix(message, "PREMIUM_REQUIRED:") {
		return false
	}
	for _, needle := range connectionNeedles {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return unexpectedEOF.MatchString(lower)
}

// unexpectedEOF pega "EOF" e "unexpected EOF" (o corte no meio do corpo, comum em download longo)
// sem casar palavras que apenas contêm essas letras.
var unexpectedEOF = regexp.MustCompile(`(^|[^a-z])eof($|[^a-z])`)

// connectionNeedles são os trechos de erro de rede do Rust e do Go (net/http) que indicam queda de
// conexão, DNS, timeout ou corte no meio do corpo. A primeira metade vem do reqwest; a segunda, do Go.
var connectionNeedles = []string{
	"error sending request", "connection reset", "connection closed", "connection aborted", "connection refused",
	"connection error", "timed out", "timeout", "operation timed out", "dns error", "failed to lookup address",
	"name or service not known", "temporary failure in name resolution", "network is unreachable",
	"no route to host", "host unreachable", "broken pipe", "tcp connect error", "request or response body error",
	"body error", "incomplete message", "unexpected end of file", "early eof", "download http incompleto",
	"parte http incompleta", "servidor http ignorou range",
	"os error 51", "os error 54", "os error 60", "os error 64", "os error 65",
	"os error 104", "os error 110", "os error 111", "os error 113",
	"no such host", "i/o timeout", "tls handshake", "use of closed network connection", "server closed idle connection",
	"transport connection broken", "http2: server sent goaway", "stream error", "read: connection", "write: connection",
	"dial tcp", "socks connect", "proxyconnect",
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
