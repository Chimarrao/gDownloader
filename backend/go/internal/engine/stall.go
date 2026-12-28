package engine

import (
	"context"
	"fmt"
	"time"
)

// Os prazos são variáveis para o teste de integração poder encurtá-los.
var (
	// stallTimeout é quanto um download pode ficar sem receber um byte no meio da transferência antes de
	// ser dado como travado (conexão que parou de responder sem cair).
	stallTimeout = 90 * time.Second
	// stallStartTimeout vale antes do primeiro progresso da tentativa: esperas de contagem regressiva
	// (BRFiles, Rapidgator) e o preparo do link podem passar de um minuto sem ser travamento.
	stallStartTimeout = 6 * time.Minute
	stallCheckEvery   = 5 * time.Second
)

// stallMaxRetries é quantas vezes um download travado volta sozinho antes de virar erro.
const stallMaxRetries = 3

// watchStall vigia uma tentativa de download: se o item continua "baixando" mas nenhum byte chega
// dentro do prazo, cancela a tentativa e marca o travamento para finish tratar. Termina quando o
// contexto da tentativa acaba. YouTube e os jobs do helper ficam de fora: eles têm progresso e
// pausas próprios (mesclagem do ffmpeg, captcha) que não geram bytes.
func (s *Service) watchStall(ctx context.Context, id string, cancel context.CancelFunc, started time.Time) {
	ticker := time.NewTicker(stallCheckEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.stalledSince(id, started, time.Now()) {
				s.mu.Lock()
				s.stalled[id] = true
				s.mu.Unlock()
				cancel()
				return
			}
		}
	}
}

// stalledSince diz se o download passou do prazo sem progresso, contando a partir do último
// progresso (ou do início da tentativa, com o prazo maior, se ainda não houve nenhum).
func (s *Service) stalledSince(id string, started, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.items[id]
	if item == nil || item.Status != "downloading" || skipsStallWatch(item.Provider) {
		return false
	}
	last, limit := started, stallStartTimeout
	if item.LastProgressAt != nil {
		if progressed := time.Unix(int64(*item.LastProgressAt), 0); progressed.After(started) {
			last, limit = progressed, stallTimeout
		}
	}
	return now.Sub(last) > limit
}

// skipsStallWatch lista os providers que não passam pelo vigia de travamento.
func skipsStallWatch(provider string) bool {
	return provider == "YouTube" || provider == "AkiraBox" || provider == "Katfile"
}

// applyStallLocked decide o destino de um download que travou: volta à fila em 3 s (até 3 vezes) ou
// vira erro. Roda com s.mu preso e devolve o evento e a espera até a próxima tentativa.
func (s *Service) applyStallLocked(current *Item) (Event, time.Duration) {
	s.stallRetries[current.ID]++
	tries := s.stallRetries[current.ID]
	current.SpeedBps, current.EtaSecs = 0, 0
	kind := "temporary"
	current.ErrorKind = &kind
	if tries > stallMaxRetries {
		message := "Download travou repetidamente sem progresso"
		current.Status, current.Error = "error", &message
		completed := nowUnix()
		current.CompletedAt = &completed
		return newStatusChanged(current.ID, "error", &message, nil), 0
	}
	message := fmt.Sprintf("Download travou — tentando novamente (%d/%d)", tries, stallMaxRetries)
	retryAt := nowUnix() + 3
	current.Status, current.Error, current.RetryAt = "pending", &message, &retryAt
	return newStatusChanged(current.ID, "pending", &message, &retryAt), 3 * time.Second
}
