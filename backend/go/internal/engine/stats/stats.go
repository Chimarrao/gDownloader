// Package stats mantém as estatísticas de velocidade da fila: um histórico
// curto em memória (um ponto por segundo) que a rota /stats/realtime entrega
// à interface. Os campos JSON imitam os do Rust em snake_case.
package stats

import (
	"sync"
	"time"
)

// RealtimeStats é um ponto da série temporal: o segundo Unix em que foi
// coletado, a soma da velocidade de todos os downloads (bytes/s) e a
// velocidade separada por host. Os nomes JSON são os mesmos do Rust.
type RealtimeStats struct {
	Timestamp     uint64            `json:"timestamp"`
	TotalSpeedBps uint64            `json:"total_speed_bps"`
	PerHostSpeed  map[string]uint64 `json:"per_host_speed"`
}

// StatsManager guarda os últimos bufferSize pontos de velocidade, descartando
// os mais antigos (comportamento de anel). O mutex protege o slice porque o
// coletor grava numa goroutine e o HTTP lê em outra.
type StatsManager struct {
	mu         sync.RWMutex
	buffer     []RealtimeStats
	bufferSize int
}

// New cria o histórico vazio com capacidade para bufferSize pontos. Valor
// zero ou negativo usa 60, ou seja, um minuto de amostras a uma por segundo.
func New(bufferSize int) *StatsManager {
	if bufferSize <= 0 {
		bufferSize = 60
	}
	return &StatsManager{
		buffer:     make([]RealtimeStats, 0, bufferSize),
		bufferSize: bufferSize,
	}
}

// RecordStats acrescenta um ponto com o segundo atual e a velocidade
// informada. Copia perHostSpeed para que alterações feitas por quem chamou
// não mudem o ponto já guardado; com o histórico cheio, descarta o mais
// antigo. É seguro chamar de várias goroutines.
func (m *StatsManager) RecordStats(totalSpeedBps uint64, perHostSpeed map[string]uint64) {
	if perHostSpeed == nil {
		perHostSpeed = map[string]uint64{}
	}
	clone := make(map[string]uint64, len(perHostSpeed))
	for host, speed := range perHostSpeed {
		clone[host] = speed
	}
	point := RealtimeStats{
		Timestamp:     uint64(time.Now().Unix()),
		TotalSpeedBps: totalSpeedBps,
		PerHostSpeed:  clone,
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.buffer = append(m.buffer, point)
	if len(m.buffer) > m.bufferSize {
		copy(m.buffer[0:], m.buffer[1:])
		m.buffer = m.buffer[:m.bufferSize]
	}
}

// LatestRealtimeStats devolve os pontos do mais antigo para o mais novo. O
// slice é copiado (novos pontos depois não mudam este resultado), mas os
// mapas de velocidade dentro de cada ponto são compartilhados: use-os só
// para leitura.
func (m *StatsManager) LatestRealtimeStats() []RealtimeStats {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]RealtimeStats, len(m.buffer))
	copy(out, m.buffer)
	return out
}

// CurrentStats devolve uma cópia do último ponto gravado, que representa a
// velocidade agora; sem nenhuma amostra ainda, devolve nil.
func (m *StatsManager) CurrentStats() *RealtimeStats {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.buffer) == 0 {
		return nil
	}
	last := m.buffer[len(m.buffer)-1]
	return &last
}

// DefaultManager é o histórico global usado pela rota /stats/realtime e pelo
// coletor de um segundo do main.go; 60 pontos guardam um minuto de amostras.
var DefaultManager = New(60)
