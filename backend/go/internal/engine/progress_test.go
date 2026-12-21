package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"gdownloader-go/internal/providers/sites"
)

// Numa retomada, os bytes que já estavam no disco não podem contar para o limite de banda:
// antes o download ficava parado "recuperando o atraso" (e a velocidade aparecia inflada).
func TestPacerIgnoraBytesJaGravadosNaRetomada(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.SetGlobalSpeedLimit(1024 * 1024) // 1 MiB/s
	const base = 500 * 1024 * 1024           // 500 MiB já no disco
	item := &Item{ID: "retomado", Status: "downloading"}
	service.mu.Lock()
	service.items[item.ID] = item
	service.mu.Unlock()

	started := time.Now()
	pacer := service.newPacer(item.ID, started, base)
	pacer.wait(base + 64*1024) // 64 KiB novos a 1 MiB/s = 62 ms, não 500 s
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("pacer esperou %v por bytes antigos", elapsed)
	}
}

func TestReportCalculaVelocidadeSoDosBytesDestaTentativa(t *testing.T) {
	service := New(openEngineDB(t), 1)
	item := &Item{ID: "x", Status: "downloading"}
	service.mu.Lock()
	service.items[item.ID] = item
	service.mu.Unlock()

	const base = 1 << 30
	started := time.Now().Add(-2 * time.Second)
	service.report("x", base+20*1024*1024, base+100*1024*1024, started, base)

	service.mu.Lock()
	speed := service.items["x"].SpeedBps
	service.mu.Unlock()
	// 20 MiB em ~2 s = ~10 MiB/s (e não 500 MiB/s, que seria contar o 1 GiB antigo)
	if speed < 8*1024*1024 || speed > 12*1024*1024 {
		t.Fatalf("velocidade = %d B/s, esperado ~10 MiB/s", speed)
	}
}

// O avanço das partes é somado na memória; o banco e a interface só são acionados de tempos em
// tempos, não a cada bloco de 32 KiB.
func TestPartsProgressNaoGravaACadaBloco(t *testing.T) {
	var events atomic.Int64
	parts := []sites.PartRange{{Index: 0, Start: 0, End: 99}, {Index: 1, Start: 100, End: 199}}
	progress := newPartsProgress(context.Background(), nil, "k", "http://x", probeResult{size: 200},
		t.TempDir()+"/arquivo.bin", parts, func(done, total uint64) { events.Add(1) }, nil)

	for chunk := uint64(1); chunk <= 5000; chunk++ {
		progress.update(int(chunk%2), chunk)
	}
	if got := events.Load(); got > 5 {
		t.Fatalf("%d eventos de progresso para 5000 blocos: deveria juntar por tempo", got)
	}
	if progress.total() != 4999+5000 {
		t.Fatalf("total = %d", progress.total())
	}
}

// Com menos de 1 s de tentativa a velocidade fica em 0: a conta com poucos milissegundos dava picos
// absurdos (886 MB/s num HD USB).
func TestReportNaoCalculaVelocidadeNoPrimeiroSegundo(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.mu.Lock()
	service.items["x"] = &Item{ID: "x", Status: "downloading"}
	service.mu.Unlock()
	service.report("x", 50*1024*1024, 100*1024*1024, time.Now().Add(-50*time.Millisecond), 0)
	service.mu.Lock()
	speed := service.items["x"].SpeedBps
	service.mu.Unlock()
	if speed != 0 {
		t.Fatalf("velocidade = %d no primeiro segundo, esperado 0", speed)
	}
}
