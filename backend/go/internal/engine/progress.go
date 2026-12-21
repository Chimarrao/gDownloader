package engine

import (
	"context"
	"database/sql"
	"sync"
	"sync/atomic"
	"time"

	"gdownloader-go/internal/providers/sites"
)

// Intervalos mínimos entre duas gravações no banco (por parte) e entre dois avisos de progresso.
// Antes cada bloco de 32 KiB gerava um UPSERT no SQLite, um stat() por parte e um evento para a
// interface: com vários downloads isso eram milhares de gravações por segundo.
const (
	partSaveInterval      = 2 * time.Second
	progressEventInterval = 150 * time.Millisecond
)

// partsProgress soma o avanço das partes na memória (um contador por parte) e só toca no banco e
// na interface de tempos em tempos.
type partsProgress struct {
	ctx        context.Context
	database   *sql.DB
	key        string
	rawURL     string
	meta       probeResult
	parts      []sites.PartRange
	onProgress ProgressFunc
	pace       func(uint64)

	got []atomic.Uint64

	mu         sync.Mutex
	lastReport time.Time
	lastSave   []time.Time
}

// newPartsProgress parte dos bytes que cada .partN já tem no disco (um stat por parte, uma vez só).
func newPartsProgress(ctx context.Context, database *sql.DB, key, rawURL string, meta probeResult, dest string, parts []sites.PartRange, onProgress ProgressFunc, pace func(uint64)) *partsProgress {
	progress := &partsProgress{
		ctx: ctx, database: database, key: key, rawURL: rawURL, meta: meta, parts: parts,
		onProgress: onProgress, pace: pace,
		got: make([]atomic.Uint64, len(parts)), lastSave: make([]time.Time, len(parts)),
	}
	for position, part := range parts {
		progress.got[position].Store(existingPartSize(partFile(dest, part.Index)))
	}
	return progress
}

// total soma os bytes de todas as partes, sem tocar no disco.
func (p *partsProgress) total() uint64 {
	var sum uint64
	for position := range p.got {
		sum += p.got[position].Load()
	}
	return sum
}

// update é chamado a cada bloco gravado de uma parte: atualiza o contador, aplica o limite de
// velocidade e, no máximo a cada intervalo, persiste a parte e avisa a interface.
func (p *partsProgress) update(position int, got uint64) {
	p.got[position].Store(got)
	total := p.total()
	if p.pace != nil {
		p.pace(total)
	}
	now := time.Now()
	p.mu.Lock()
	reportDue := now.Sub(p.lastReport) >= progressEventInterval
	if reportDue {
		p.lastReport = now
	}
	saveDue := now.Sub(p.lastSave[position]) >= partSaveInterval
	if saveDue {
		p.lastSave[position] = now
	}
	p.mu.Unlock()
	if saveDue {
		savePart(p.ctx, p.database, p.key, p.rawURL, p.meta, p.parts[position], got)
	}
	if reportDue && p.onProgress != nil {
		p.onProgress(total, p.meta.size)
	}
}

// flush grava no banco o valor atual da parte (usado quando a parte termina ou para).
func (p *partsProgress) flush(position int) {
	savePart(p.ctx, p.database, p.key, p.rawURL, p.meta, p.parts[position], p.got[position].Load())
}

// report avisa a interface do total atual, sem esperar o intervalo.
func (p *partsProgress) report() {
	if p.onProgress != nil {
		p.onProgress(p.total(), p.meta.size)
	}
}
