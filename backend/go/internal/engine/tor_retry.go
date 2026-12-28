package engine

import (
	"fmt"
	"strings"
	"time"
)

const (
	// torRetryDelay é a pausa entre duas trocas de circuito: menos que isso nem dá tempo de o circuito
	// novo se formar antes de ser abandonado pela tentativa seguinte.
	torRetryDelay = 20 * time.Second
	// torLimitMaxRetries é o teto de trocas de circuito (~100 min) antes de desistir do arquivo.
	torLimitMaxRetries = 300
	// megaTorAutoDisable é quantas trocas sem sucesso bastam para o Mega: ele bloqueia quase toda a
	// saída do Tor, então o Tor é desligado só neste download e ele segue pela conexão direta.
	megaTorAutoDisable = 15
)

// torRetryLocked troca o circuito Tor de um download "Tor ao atingir o limite" (ou "Tor obrigatório")
// que bateu num limite do host ou esgotou as tentativas comuns: em vez de esperar o mesmo IP
// liberar, tenta de novo em 20 s por outro circuito. Devolve o evento e a espera, e true quando
// assumiu a falha. Roda com s.mu preso, depois de finishStatus ter classificado a falha.
func (s *Service) torRetryLocked(current *Item) (Event, time.Duration, bool) {
	if s.torPort == 0 || !(current.AutoTorOnLimit || current.TorRequired) || !torRetryable(current) {
		return Event{}, 0, false
	}
	current.TorLimitRetries++
	if current.TorLimitRetries >= torLimitMaxRetries {
		message := "Limite de tentativas via Tor atingido — o arquivo pode estar indisponível"
		current.Status, current.Error = "error", &message
		kind := "temporary"
		current.ErrorKind = &kind
		return newStatusChanged(current.ID, "error", &message, nil), 0, true
	}
	if strings.EqualFold(current.Provider, "mega") && current.AutoTorOnLimit && !current.TorRequired && current.TorLimitRetries >= megaTorAutoDisable {
		current.AutoTorOnLimit = false
		current.NetworkRoute = nil
		s.recordLater(current.ID, "network", fmt.Sprintf(
			"Tor desativado automaticamente pra este download depois de %d trocas de circuito sem sucesso (o Mega bloqueia a maior parte da saída do Tor) — voltando a tentar por conexão direta",
			current.TorLimitRetries))
	} else {
		s.rotateRouteLocked(current)
	}
	message := "Limite do host: trocando de circuito Tor e tentando de novo."
	retryAt := nowUnix() + uint64(torRetryDelay/time.Second)
	current.Status, current.Error, current.RetryAt = "pending", &message, &retryAt
	kind := "temporary"
	current.ErrorKind = &kind
	current.SpeedBps, current.EtaSecs = 0, uint64(torRetryDelay/time.Second)
	return newStatusChanged(current.ID, "pending", &message, &retryAt), torRetryDelay, true
}

// torRetryable diz se a falha que acabou de ser classificada merece trocar de circuito: um limite do
// host, ou um erro comum que esgotou as tentativas. Falha permanente (removido, premium...) não.
func torRetryable(current *Item) bool {
	if current.Status == "rate_limited" {
		return true
	}
	if current.Status != "error" || current.ErrorKind == nil {
		return false
	}
	return *current.ErrorKind == "temporary" || *current.ErrorKind == "network"
}

// rotateRouteLocked dá um circuito novo ao download e a todos os downloads do mesmo provider que
// dividiam o circuito dele: o limite é do circuito (do IP de saída), então trocar só o de quem
// detectou deixaria os outros batendo no mesmo IP. Roda com s.mu preso.
func (s *Service) rotateRouteLocked(current *Item) {
	host, port := s.torAddressLocked()
	var oldUser string
	next := uint32(1)
	if current.NetworkRoute != nil {
		next = current.NetworkRoute.CircuitChanges + 1
		if current.NetworkRoute.ProxyUsername != nil {
			oldUser = *current.NetworkRoute.ProxyUsername
		}
	}
	route := newTorRoute(current.ID, host, port, next)
	current.NetworkRoute = route
	s.recordLater(current.ID, "network", "Rate-limit detectado; circuito Tor trocado (compartilhado com outros downloads deste host)")
	if oldUser == "" {
		return
	}
	for _, other := range s.items {
		if other.ID == current.ID || other.Provider != current.Provider || other.NetworkRoute == nil ||
			other.NetworkRoute.ProxyUsername == nil || *other.NetworkRoute.ProxyUsername != oldUser {
			continue
		}
		shared := *route
		other.NetworkRoute = &shared
		s.recordLater(other.ID, "network", "Circuito Tor trocado — outro download do mesmo host bateu rate-limit no circuito compartilhado")
	}
}

// recordLater grava um evento do log sem segurar o mutex da fila (s.record fala com o banco).
func (s *Service) recordLater(id, kind, message string) {
	go s.record(id, kind, message)
}
