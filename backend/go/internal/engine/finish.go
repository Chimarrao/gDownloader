package engine

import (
	"context"
	"time"
)

// report atualiza bytes baixados, tamanho, taxa (média desta tentativa, sem contar os `base` bytes que
// já existiam) e ETA do item sob s.mu, marca
// last_progress_at e publica o evento progress com o package_id corrente.
func (s *Service) report(id string, got, total uint64, started time.Time, base uint64) {
	s.mu.Lock()
	current := s.items[id]
	if current == nil {
		s.mu.Unlock()
		return
	}
	current.BytesDownloaded = got
	current.Size = total
	elapsed := time.Since(started).Seconds()
	// Só calcula a velocidade depois de 1 s de tentativa: com poucos milissegundos decorridos a conta
	// dá picos absurdos (ex.: 886 MB/s num HD USB).
	if elapsed >= 1 && got >= base {
		// só os bytes desta tentativa: numa retomada `got` já inclui o que estava no disco
		current.SpeedBps = uint64(float64(got-base) / elapsed)
		if total > got && current.SpeedBps > 0 {
			current.EtaSecs = (total - got) / current.SpeedBps
		}
	}
	stamp := nowUnix()
	current.LastProgressAt = &stamp
	speed, eta := current.SpeedBps, current.EtaSecs
	packageID := current.PackageID
	s.mu.Unlock()
	s.publish(newProgress(id, got, total, speed, eta, "downloading", packageID))
}

// finish encerra a tentativa: limpa cancels/running, trata o travamento, valida o arquivo com
// checkCompleted quando a transferência terminou sem erro e chama finishStatus para decidir o
// estado; persiste o snapshot, publica o evento e agenda retry e/ou o scheduler conforme a decisão.
func (s *Service) finish(id string, done uint64, ctx context.Context, err error) {
	s.mu.Lock()
	delete(s.cancels, id)
	delete(s.running, id)
	current := s.items[id]
	if current == nil {
		s.mu.Unlock()
		s.schedule()
		return
	}
	current.BytesDownloaded = done
	if s.stalled[id] && err != nil {
		// O vigia cancelou a tentativa por falta de progresso: não é pausa, é travamento.
		delete(s.stalled, id)
		event, retryAfter := s.applyStallLocked(current)
		s.settle(id, current, &event, true, retryAfter, false)
		return
	}
	delete(s.stalled, id)
	if err == nil && current.Status != "paused" && current.Status != "cancelled" && !current.IsFolder {
		var found bool
		if err, found = s.verifyDownloaded(id, done, current); !found {
			return
		}
		current = s.items[id]
	}
	event, schedule, retryAfter := finishStatus(current, ctx, err)
	failed := err != nil && ctx.Err() == nil
	if failed {
		if torEvent, torWait, handled := s.torRetryLocked(current); handled {
			event, retryAfter = &torEvent, torWait
		}
	}
	if current.Status == "complete" {
		delete(s.stallRetries, id)
	}
	s.settle(id, current, event, schedule, retryAfter, failed && current.Status == "rate_limited")
}

// verifyDownloaded confere o arquivo pronto (tamanho, hash esperado, assinatura) sem segurar o mutex da
// fila, que o chamador (finish) tem preso ao entrar e que esta função devolve preso. found é false se o
// download sumiu da fila durante a conferência.
func (s *Service) verifyDownloaded(id string, done uint64, current *Item) (err error, found bool) {
	path, size, hash := current.DestPath, current.Size, current.ExpectedHash
	s.mu.Unlock()
	if hash != nil {
		s.publish(newStatus(id, "verifying"))
	}
	err = checkCompleted(path, size, hash)
	s.mu.Lock()
	refreshed := s.items[id]
	if refreshed == nil {
		s.mu.Unlock()
		s.schedule()
		return err, false
	}
	refreshed.BytesDownloaded = done
	return err, true
}

// settle fecha o finish: com o mutex preso (herdado de finish), tira a cópia do item, solta o mutex,
// grava, publica o evento, agenda a próxima tentativa e, se foi limite do host, tenta a reconexão.
func (s *Service) settle(id string, current *Item, event *Event, schedule bool, retryAfter time.Duration, reconnect bool) {
	snapshot := *current
	s.mu.Unlock()
	_ = Save(context.Background(), s.db, snapshot)
	if event != nil {
		s.publish(*event)
	}
	if retryAfter > 0 {
		time.AfterFunc(retryAfter, func() { s.schedule() })
	}
	if reconnect {
		go s.maybeReconnect()
	}
	if schedule {
		s.schedule()
	}
}

// finishStatus decide o estado final a partir do contexto e do erro: contexto
// cancelado/pausa preserva ou marca paused sem evento duplicado; falhas viram
// corrupted (checkError) ou decisão de applyFailure; sucesso marca complete com
// CompletedAt e gera o evento complete.
func finishStatus(current *Item, ctx context.Context, err error) (*Event, bool, time.Duration) {
	if err != nil && (ctx.Err() != nil || current.Status == "paused" || current.Status == "cancelled") {
		if current.Status == "pending" || current.Status == "cancelled" {
			return nil, true, 0
		}
		alreadyPaused := current.Status == "paused"
		current.Status = "paused"
		current.SpeedBps = 0
		if alreadyPaused {
			return nil, true, 0
		}
		event := newStatus(current.ID, "paused")
		return &event, true, 0
	}
	if err != nil {
		if current.Status == "paused" || current.Status == "pending" || current.Status == "cancelled" {
			return nil, true, 0
		}
		if event, schedule, ok := corruptedStatus(current, err); ok {
			return event, schedule, 0
		}
		return applyFailure(current, err.Error())
	}
	if current.Status == "paused" || current.Status == "cancelled" {
		return nil, true, 0
	}
	finished := nowUnix()
	current.Status = "complete"
	current.CompletedAt = &finished
	current.SpeedBps = 0
	current.EtaSecs = 0
	current.Error = nil
	current.ErrorKind = nil
	current.NetworkRetries = 0
	event := newComplete(current.ID, current.DestPath)
	return &event, true, 0
}

// markReading põe o download no estado "verifying" (a interface mostra "Lendo") enquanto o motor
// lê o disco: junção das partes ou verificação do arquivo. Sem isso o item parecia parado em
// "baixando" com a barra cheia e velocidade zero.
func (s *Service) markReading(id string) {
	s.mu.Lock()
	current := s.items[id]
	if current == nil || current.Status != "downloading" {
		s.mu.Unlock()
		return
	}
	current.Status = "verifying"
	current.SpeedBps = 0
	current.EtaSecs = 0
	snapshot := *current
	s.mu.Unlock()
	_ = Save(context.Background(), s.db, snapshot)
	s.publish(newStatus(id, "verifying"))
}
