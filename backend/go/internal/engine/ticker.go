package engine

import (
	"context"
	"time"

	"gdownloader-go/internal/engine/stats"
)

// statsTickBody é o evento stats_tick do WebSocket: a velocidade somada e por host, uma vez por
// segundo. É o que desenha o gráfico de velocidade da interface.
type statsTickBody struct {
	Type          string            `json:"type"`
	Timestamp     uint64            `json:"timestamp"`
	TotalSpeedBps uint64            `json:"total_speed_bps"`
	PerHostSpeed  map[string]uint64 `json:"per_host_speed"`
}

// RunTicker roda o relógio de um segundo da fila até o contexto acabar: grava a velocidade no
// histórico do /stats/realtime, avisa a interface (stats_tick) e confere o kill switch do Tor.
// É chamado uma vez pelo main, numa goroutine que termina quando o contexto é cancelado.
func (s *Service) RunTicker(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick()
		}
	}
}

// tick faz um passo do relógio: soma a velocidade dos downloads ativos, por provider.
func (s *Service) tick() {
	s.mu.Lock()
	var total uint64
	perHost := map[string]uint64{}
	for _, item := range s.items {
		if item.Status == "downloading" {
			total += item.SpeedBps
			perHost[item.Provider] += item.SpeedBps
		}
	}
	s.mu.Unlock()
	stats.DefaultManager.RecordStats(total, perHost)
	s.publish(Event{body: statsTickBody{Type: "stats_tick", Timestamp: uint64(time.Now().Unix()), TotalSpeedBps: total, PerHostSpeed: perHost}})
}

// stopTorlessDownloads devolve à fila, esperando o Tor, os downloads em andamento que exigem Tor
// quando o Tor some (a porta zera e o modo global está desligado). É o kill switch: o download não
// pode continuar por outro caminho. Os itens voltam sozinhos quando o Tor volta (schedule).
func (s *Service) stopTorlessDownloads() {
	s.mu.Lock()
	var snapshots []Item
	var cancels []context.CancelFunc
	for id, item := range s.items {
		if item.Status != "downloading" || !item.TorRequired || s.torUpLocked() {
			continue
		}
		hint, kind := torWaitMessage, "tor_required"
		item.Status, item.SpeedBps, item.EtaSecs = "pending", 0, 0
		item.Error, item.ErrorKind = &hint, &kind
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
		s.record(item.ID, "network", "Kill switch Tor: o Tor caiu, download devolvido à fila")
		s.publish(newStatus(item.ID, "pending"))
	}
}
