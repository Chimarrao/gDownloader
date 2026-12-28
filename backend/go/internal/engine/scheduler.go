package engine

import (
	"context"
	"sort"
	"time"
)

const torWaitMessage = "Aguardando Tor (kill switch ativo para este download)"

// schedule inicia downloads pendentes até o limite. Com a pausa global
// ligada, não começa nada. Item com Tor obrigatório e sem porta fica
// pendente: este processo não sobe o Tor.
func (s *Service) schedule() {
	s.mu.Lock()
	snapshots := s.noteTorWaitLocked()
	var ids []string
	if !s.pausedAll {
		ids = s.selectPendingLocked()
	}
	s.mu.Unlock()
	for _, item := range snapshots {
		_ = Save(context.Background(), s.db, item)
	}
	for _, id := range ids {
		go s.run(id)
	}
}

// noteTorWaitLocked marca os pendentes que exigem Tor sem porta com o texto e
// o tipo tor_required, e retira essa marca quando a espera acabou; devolve as
// cópias alteradas para gravar fora do lock. Roda com s.mu preso.
func (s *Service) noteTorWaitLocked() []Item {
	var changed []Item
	for _, item := range s.items {
		if item.Status != "pending" {
			continue
		}
		waiting := item.TorRequired && !s.torUpLocked()
		kind := ""
		if item.ErrorKind != nil {
			kind = *item.ErrorKind
		}
		if waiting && kind != "tor_required" {
			hint := torWaitMessage
			torKind := "tor_required"
			item.Error = &hint
			item.ErrorKind = &torKind
			changed = append(changed, *item)
			continue
		}
		if !waiting && kind == "tor_required" {
			item.Error = nil
			item.ErrorKind = nil
			changed = append(changed, *item)
		}
	}
	return changed
}

// startCandidate é um item que poderia começar agora, com o que a ordenação precisa.
type startCandidate struct {
	id       string
	provider string
	priority int32
	created  uint64
}

// selectPendingLocked escolhe os IDs que ocupam as vagas livres (máximo menos
// ativos): maior prioridade primeiro, depois o provider com menos downloads
// ativos e, por fim, o mais antigo. Ignora quem já roda e quem exige Tor sem
// porta. Respeita o limite de gravações por volume externo (volumes.go).
// Roda com s.mu preso e devolve no máximo o número de vagas.
func (s *Service) selectPendingLocked() []string {
	slots := s.maxActive - s.activeCountLocked()
	if slots < 1 {
		return nil
	}
	pending, activeByProvider, writersByVolume := s.collectCandidatesLocked()
	sort.Slice(pending, func(i, j int) bool {
		if pending[i].priority != pending[j].priority {
			return pending[i].priority > pending[j].priority
		}
		left := activeByProvider[pending[i].provider]
		right := activeByProvider[pending[j].provider]
		if left != right {
			return left < right
		}
		return pending[i].created < pending[j].created
	})
	ids := make([]string, 0, slots)
	for _, candidate := range pending {
		if len(ids) >= slots {
			break
		}
		if vol := volumeFor(s.items[candidate.id].DestPath); vol.external {
			if writersByVolume[vol.key] >= externalMaxWriters {
				continue
			}
			writersByVolume[vol.key]++
		}
		ids = append(ids, candidate.id)
	}
	return ids
}

// collectCandidatesLocked percorre a fila uma vez: junta quem pode começar e conta os downloads
// ativos por provider e as gravações por volume externo. Roda com s.mu preso.
func (s *Service) collectCandidatesLocked() ([]startCandidate, map[string]int, map[string]int) {
	activeByProvider := map[string]int{}
	writersByVolume := map[string]int{}
	var pending []startCandidate
	for _, item := range s.items {
		if item.Status == "downloading" || item.Status == "verifying" {
			activeByProvider[item.Provider]++
			if vol := volumeFor(item.DestPath); vol.external {
				writersByVolume[vol.key]++
			}
		}
		if !canStart(item) || s.running[item.ID] {
			continue
		}
		if item.TorRequired && !s.torUpLocked() {
			continue
		}
		pending = append(pending, startCandidate{
			id: item.ID, provider: item.Provider, priority: item.Priority, created: item.CreatedAt,
		})
	}
	return pending, activeByProvider, writersByVolume
}

// claimLocked reserva a vaga. bypass ignora a pausa global e o limite,
// mas não ignora o Tor obrigatório.
func (s *Service) claimLocked(id string) (bool, Item, bool) {
	item := s.items[id]
	if item == nil {
		return false, Item{}, false
	}
	bypass := s.bypass[id]
	delete(s.bypass, id)
	switch item.Status {
	case "complete", "cancelled", "paused", "error", "corrupted", "disk_full", "waiting_captcha":
		return false, *item, true
	}
	if !canStart(item) && item.Status != "downloading" {
		return false, *item, true
	}
	if item.TorRequired && !s.torUpLocked() {
		hint := torWaitMessage
		kind := "tor_required"
		item.Error = &hint
		item.ErrorKind = &kind
		item.Status = "pending"
		return false, *item, true
	}
	if s.pausedAll && !bypass {
		return false, *item, true
	}
	if !bypass && s.activeCountLocked() >= s.maxActive {
		item.Status = "pending"
		return false, *item, true
	}
	if !bypass && s.externalWritersFullLocked(item) {
		item.Status = "pending"
		return false, *item, true
	}
	now := nowUnix()
	item.Status = "downloading"
	if item.StartedAt == nil {
		item.StartedAt = &now
	}
	item.SpeedBps = 0
	item.EtaSecs = 0
	item.Error = nil
	item.ErrorKind = nil
	return true, *item, true
}

// activeCountLocked conta downloads baixando ou verificando para comparar com
// o máximo permitido; precisa de s.mu preso.
func (s *Service) activeCountLocked() int {
	count := 0
	for _, item := range s.items {
		if item.Status == "downloading" || item.Status == "verifying" {
			count++
		}
	}
	return count
}

func nowUnix() uint64 {
	return uint64(time.Now().Unix())
}

// canStart é verdadeiro para pendente e para rate_limited cujo retry_at já passou.
func canStart(item *Item) bool {
	if item.Status != "pending" && item.Status != "rate_limited" {
		return false
	}
	return item.RetryAt == nil || *item.RetryAt <= nowUnix()
}

// externalWritersFullLocked diz se o volume externo deste item já está com o máximo de downloads
// gravando (ver volumes.go). Disco interno nunca enche. Precisa de s.mu preso.
func (s *Service) externalWritersFullLocked(item *Item) bool {
	vol := volumeFor(item.DestPath)
	if !vol.external {
		return false
	}
	writers := 0
	for _, other := range s.items {
		if other.ID != item.ID && (other.Status == "downloading" || other.Status == "verifying") && volumeFor(other.DestPath) == vol {
			writers++
		}
	}
	return writers >= externalMaxWriters
}
