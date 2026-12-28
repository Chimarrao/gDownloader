package engine

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// hostWaitFloor é o menor prazo aceito quando o servidor informa quanto falta para liberar. Perto
// do instante exato em que a cota do Mega libera, ele chega a mandar "x-mega-time-left: 0" várias
// vezes ainda dentro da janela bloqueada; sem um piso isso virava tentativa imediata, outro 509,
// outra tentativa... (visto ao vivo: ~20 tentativas em 10 s, até o Mega bloquear por mais tempo).
const hostWaitFloor = 10

// hostWaitError devolve o erro RATE_LIMIT quando uma resposta de erro traz, nos cabeçalhos, o tempo
// real até o host liberar o download: x-mega-time-left (CDN do Mega, no 509) ou Retry-After em
// segundos. Sem nenhum dos dois devolve nil. O motor lê o prefixo e agenda a nova tentativa para
// depois desse prazo, em vez de um palpite.
func hostWaitError(resp *http.Response) error {
	secs, ok := headerSeconds(resp.Header, "X-Mega-Time-Left")
	if !ok {
		secs, ok = headerSeconds(resp.Header, "Retry-After")
	}
	if !ok {
		return nil
	}
	if secs < hostWaitFloor {
		secs = hostWaitFloor
	}
	return fmt.Errorf("RATE_LIMIT:%d:O host confirmou %s até liberar o download (HTTP %d)", secs, humanWait(secs), resp.StatusCode)
}

// headerSeconds lê um cabeçalho que traz um número inteiro de segundos.
func headerSeconds(header http.Header, name string) (uint64, bool) {
	value := strings.TrimSpace(header.Get(name))
	if value == "" {
		return 0, false
	}
	secs, err := strconv.ParseUint(value, 10, 64)
	return secs, err == nil
}

// humanWait escreve um prazo em segundos como "2h 05min", "7min" ou "40s".
func humanWait(secs uint64) string {
	switch {
	case secs >= 3600:
		return fmt.Sprintf("%dh %02dmin", secs/3600, (secs%3600)/60)
	case secs >= 60:
		return fmt.Sprintf("%dmin", secs/60)
	default:
		return fmt.Sprintf("%ds", secs)
	}
}

// bandwidthLimit reconhece o limite de tráfego do Mega (HTTP 509): o código no texto, a frase do
// servidor ou o domínio do CDN dele (a sonda de Range cita o endereço no erro).
var bandwidthLimit = regexp.MustCompile(`(?i)\b509\b|bandwidth limit exceeded|userstorage\.mega\.(co\.)?nz`)

// bandwidthDecision trata o 509 SEM prazo informado: reagenda com 5 min × (tentativa+1), no máximo
// 30 min, só como cadência de revalidação. O arquivo parcial é preservado. O texto avisa que o
// servidor não disse quando libera (diferente da espera confirmada por cabeçalho).
func bandwidthDecision(attempt uint32) failureDecision {
	delay := time.Duration(5*(attempt+1)) * time.Minute
	if delay > 30*time.Minute {
		delay = 30 * time.Minute
	}
	decision := rateLimitDecision(fmt.Sprintf(
		"RATE_LIMIT:%d:Mega respondeu HTTP 509 (cota de tráfego deste IP). O servidor não informou quando libera a cota; o arquivo parcial será preservado e revalidado automaticamente",
		int(delay.Seconds()),
	))
	// A cadência é só nossa: o servidor não informou prazo, então a tela não mostra relógio.
	decision.kind = "rate_limit"
	return decision
}
