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

// finish encerra a tentativa limpando cancels/running, valida o arquivo com
// checkCompleted quando a transferência terminou sem erro e chama finishStatus
// para decidir o estado; persiste o snapshot, publica o evento e agenda retry
// e/ou o scheduler conforme a decisão.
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
		snapshot := *current
		s.mu.Unlock()
		_ = Save(context.Background(), s.db, snapshot)
		s.publish(event)
		if retryAfter > 0 {
			time.AfterFunc(retryAfter, func() { s.schedule() })
		}
		s.schedule()
		return
	}
	delete(s.stalled, id)
	if err == nil && current.Status != "paused" && current.Status != "cancelled" && !current.IsFolder {
		path, size, hash := current.DestPath, current.Size, current.ExpectedHash
		s.mu.Unlock()
		if hash != nil {
			s.publish(newStatus(id, "verifying"))
		}
		err = checkCompleted(path, size, hash)
		s.mu.Lock()
		current = s.items[id]
		if current == nil {
			s.mu.Unlock()
			s.schedule()
			return
		}
		current.BytesDownloaded = done
	}
	event, schedule, retryAfter := finishStatus(current, ctx, err)
	if err != nil && ctx.Err() == nil {
		if torEvent, torWait, handled := s.torRetryLocked(current); handled {
			event, retryAfter = &torEvent, torWait
		}
	}
	if current.Status == "complete" {
		delete(s.stallRetries, id)
	}
	rateLimited := current.Status == "rate_limited" && err != nil && ctx.Err() == nil
	snapshot := *current
	s.mu.Unlock()
	_ = Save(context.Background(), s.db, snapshot)
	if event != nil {
		s.publish(*event)
	}
	if retryAfter > 0 {
		time.AfterFunc(retryAfter, func() { s.schedule() })
	}
	if rateLimited {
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
