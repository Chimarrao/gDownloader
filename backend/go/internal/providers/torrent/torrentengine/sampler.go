package torrentengine

import "time"

// sampleLoop atualiza as taxas de download/upload a cada segundo enquanto o
// daemon estiver vivo. Cada registro é amostrado fora de e.mu para não travar
// chamadas HTTP; torrents sem metadados ainda são ignorados até o GotInfo.
func (e *Engine) sampleLoop() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		for _, rec := range e.snapshotRecords() {
			sampleRecord(rec)
		}
	}
}

// sampleRecord lê os contadores acumulados do client, calcula a taxa desde a
// última amostra e grava read/write/taxas sob rec.mu; se o Torrent ainda não
// tem metadados, mantém os valores anteriores sem erro.
func sampleRecord(rec *record) {
	rec.mu.Lock()
	t := rec.t
	last := rec.lastSample
	lastRead := rec.lastRead
	lastWrite := rec.lastWrite
	rec.mu.Unlock()
	if t == nil {
		return
	}
	select {
	case <-t.GotInfo():
	default:
		return
	}
	stats := t.Stats()
	read := stats.BytesReadUsefulData.Int64()
	written := stats.BytesWrittenData.Int64()
	elapsed := time.Since(last).Seconds()
	if elapsed <= 0 {
		elapsed = 1
	}
	downBps, upBps := sampleRates(read, written, lastRead, lastWrite, elapsed)
	rec.mu.Lock()
	rec.lastRead = read
	rec.lastWrite = written
	rec.lastSample = time.Now()
	rec.downBps = downBps
	rec.upBps = upBps
	rec.mu.Unlock()
}

// sampleRates converte a diferença de contadores em bytes por segundo; a
// primeira amostra (contador anterior zero) fica em 0 para não gerar pico falso,
// e contadores que andaram para trás são tratados como sem tráfego.
func sampleRates(read, written, lastRead, lastWrite int64, elapsed float64) (uint64, uint64) {
	downBps := uint64(0)
	upBps := uint64(0)
	if lastRead > 0 && read > lastRead {
		downBps = uint64(float64(read-lastRead) / elapsed)
	}
	if lastWrite > 0 && written > lastWrite {
		upBps = uint64(float64(written-lastWrite) / elapsed)
	}
	return downBps, upBps
}
