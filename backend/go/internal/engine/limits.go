package engine

import (
	"context"
	"sort"
	"sync"
	"time"
)

const minSharedBytesPerSec = 65_536

// SetMaxConcurrent muda só quantos downloads podem andar juntos.
// A banda total que já estava configurada permanece.
func (s *Service) SetMaxConcurrent(maxConcurrent int) {
	s.mu.Lock()
	global := s.globalBps
	s.mu.Unlock()
	s.SetLimits(maxConcurrent, global)
}

// SetGlobalSpeedLimit muda só o teto total de banda, em bytes/s (0 = livre).
// Mantém o máximo de downloads simultâneos que já estava valendo.
func (s *Service) SetGlobalSpeedLimit(bytesPerSec uint64) {
	s.mu.Lock()
	maxActive := s.maxActive
	s.mu.Unlock()
	s.SetLimits(maxActive, bytesPerSec)
}

// SetLimits aplica o máximo de downloads simultâneos e o teto total de banda.
// maxConcurrent menor que 1 vira 1, o mesmo piso do Rust. globalBytesPerSec 0
// deixa a banda livre, e aí vale só o limite de cada download.
// Se o novo máximo for menor que o que já está baixando, os excedentes voltam
// para pendente: menor prioridade primeiro e, no empate, os mais recentes.
func (s *Service) SetLimits(maxConcurrent int, globalBytesPerSec uint64) {
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	s.mu.Lock()
	s.maxActive = maxConcurrent
	s.globalBps = globalBytesPerSec
	excess := s.excessIDsLocked()
	cancels := make([]context.CancelFunc, 0, len(excess))
	snapshots := make([]Item, 0, len(excess))
	for _, id := range excess {
		item := s.items[id]
		if item == nil || item.Status != "downloading" {
			continue
		}
		item.Status = "pending"
		item.SpeedBps = 0
		item.EtaSecs = 0
		snapshots = append(snapshots, *item)
		if cancel := s.cancels[id]; cancel != nil {
			cancels = append(cancels, cancel)
		}
	}
	s.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	for _, item := range snapshots {
		_ = Save(context.Background(), s.db, item)
		s.record(item.ID, "queued", "Devolvido à fila (limite reduzido)")
		s.publish(newStatus(item.ID, "pending"))
	}
	s.schedule()
}

// pacer segura a cópia de UM download no ritmo efetivo dele. O teto é recalculado só a cada 500 ms
// (calcular exige o mutex da fila e percorre todos os itens, e a cópia chama o pacer a cada bloco
// de 32 KiB). A conta usa só os bytes baixados NESTA tentativa (`base` é o que já estava no disco):
// antes um download retomado contava os bytes antigos como se fossem recentes e ficava parado
// esperando "recuperar o atraso".
type pacer struct {
	service *Service
	id      string
	started time.Time
	base    uint64

	mu      sync.Mutex
	limit   uint64
	checked time.Time
}

// newPacer cria o pacer de um download que começou agora com `base` bytes já gravados.
func (s *Service) newPacer(id string, started time.Time, base uint64) *pacer {
	return &pacer{service: s, id: id, started: started, base: base}
}

// wait dorme o necessário para a média da tentativa respeitar o limite. `done` é o total gravado.
func (p *pacer) wait(done uint64) {
	if done <= p.base {
		return
	}
	p.mu.Lock()
	if time.Since(p.checked) >= 500*time.Millisecond {
		p.limit = p.service.effectiveBytesPerSec(p.id)
		p.checked = time.Now()
	}
	limit := p.limit
	p.mu.Unlock()
	if limit == 0 {
		return
	}
	expected := float64(done-p.base) / float64(limit)
	if wait := expected - time.Since(p.started).Seconds(); wait > 0 {
		time.Sleep(time.Duration(wait * float64(time.Second)))
	}
}

// effectiveBytesPerSec calcula o teto instantâneo deste item em bytes/s: o
// limite individual (KiB/s convertido) e a cota do teto global dividida entre
// os downloads ativos, com piso de 64 KiB/s para a cota. Se só um dos dois
// existe, vale ele; sem nenhum, zero libera a velocidade.
func (s *Service) effectiveBytesPerSec(id string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := 0
	var individual uint64
	for _, item := range s.items {
		if item.Status == "downloading" {
			active++
		}
		if item.ID == id {
			individual = item.SpeedLimitKib * 1024
		}
	}
	if active < 1 {
		active = 1
	}
	global := s.globalBps
	share := uint64(0)
	if global > 0 {
		share = global / uint64(active)
		if share < minSharedBytesPerSec {
			share = minSharedBytesPerSec
		}
	}
	switch {
	case global == 0 && individual == 0:
		return 0
	case global == 0:
		return individual
	case individual == 0:
		return share
	default:
		if individual < share {
			return individual
		}
		return share
	}
}

// excessIDsLocked escolhe, entre os que estão baixando, os IDs que sobram
// quando passam do máximo: menor prioridade fica por último e, no empate,
// quem começou mais recentemente é devolvido à fila.
func (s *Service) excessIDsLocked() []string {
	type slot struct {
		id       string
		priority int32
		since    uint64
	}
	var active []slot
	for _, item := range s.items {
		if item.Status != "downloading" {
			continue
		}
		since := item.CreatedAt
		if item.StartedAt != nil {
			since = *item.StartedAt
		}
		active = append(active, slot{id: item.ID, priority: item.Priority, since: since})
	}
	if len(active) <= s.maxActive {
		return nil
	}
	sort.Slice(active, func(i, j int) bool {
		if active[i].priority != active[j].priority {
			return active[i].priority > active[j].priority
		}
		return active[i].since < active[j].since
	})
	excess := active[s.maxActive:]
	ids := make([]string, len(excess))
	for i, slot := range excess {
		ids[i] = slot.id
	}
	return ids
}
