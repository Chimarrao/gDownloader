package torrentengine

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/google/uuid"
)

// NewEngine cria o motor de torrents, inicia o sampler de taxas em background e
// deixa os clients e torrents persistidos para serem carregados depois (o main
// chama LoadPersisted após abrir o banco e configurar a porta do Tor).
func NewEngine(db *sql.DB) *Engine {
	e := &Engine{db: db, managed: map[string]*record{}}
	go e.sampleLoop()
	return e
}

// Add registra um magnet ou arquivo .torrent e inicia o download em destDir.
// Com torRequired=true o torrent só sobe se existir client Tor configurado;
// nunca há fallback silencioso para a rede direta.
func (e *Engine) Add(source, destDir string, torRequired bool) (*TorrentStatus, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, errors.New("fonte do torrent vazia")
	}
	if destDir == "" {
		return nil, errors.New("pasta de destino vazia")
	}
	id := uuid.NewString()
	rec, err := e.startTorrent(id, source, destDir, torRequired, false, nil)
	if err != nil {
		return nil, err
	}
	rec.createdAt = time.Now().Unix()
	e.persistInsert(rec)
	e.mu.Lock()
	e.managed[id] = rec
	e.mu.Unlock()
	return e.statusOf(rec), nil
}

// startTorrent monta spec e storage do destino, escolhe o client (direto ou Tor)
// e arma a goroutine que só libera o download quando os metadados chegam. Com
// paused=true o torrent já nasce com dados desligados, inclusive antes do GotInfo.
func (e *Engine) startTorrent(id, source, destDir string, torRequired, paused bool, selection map[int]bool) (*record, error) {
	kind := sourceKindOf(source)
	spec, err := specFromSource(source, kind)
	if err != nil {
		return nil, err
	}
	st, err := e.destStorage(destDir)
	if err != nil {
		return nil, fmt.Errorf("falha ao preparar pasta de destino: %w", err)
	}
	spec.Storage = st

	cl, err := e.clientFor(torRequired)
	if err != nil {
		return nil, err
	}
	t, _, err := cl.AddTorrentSpec(spec)
	if err != nil {
		return nil, fmt.Errorf("falha ao adicionar torrent: %w", err)
	}

	rec := &record{
		id:          id,
		source:      source,
		sourceKind:  kind,
		destDir:     destDir,
		torRequired: torRequired,
		paused:      paused,
		t:           t,
		selection:   selection,
		lastSample:  time.Now(),
	}

	go waitForMetadata(t, rec)
	if paused {
		t.DisallowDataDownload()
	}
	return rec, nil
}

// waitForMetadata espera o GotInfo do torrent: ao receber os metadados aplica a
// seleção salva e libera o download inteiro, exceto se o registro estiver pausado;
// após 10 minutos sem metadados grava o erro de timeout exibido na interface.
func waitForMetadata(t *torrent.Torrent, rec *record) {
	select {
	case <-t.GotInfo():
		rec.mu.Lock()
		applySelectionLocked(t, rec.selection)
		shouldPause := rec.paused
		rec.mu.Unlock()
		if shouldPause {
			t.DisallowDataDownload()
		} else {
			t.DownloadAll()
		}
	case <-time.After(10 * time.Minute):
		rec.mu.Lock()
		rec.err = "tempo esgotado esperando metadados do torrent (sem peers?)"
		rec.mu.Unlock()
	}
}

// applySelectionLocked configura os arquivos do torrent conforme a seleção: uma
// seleção nil baixa tudo; caso contrário só os índices marcados são baixados e
// os demais são cancelados. O chamador deve segurar rec.mu (ou estar no setup).
func applySelectionLocked(t *torrent.Torrent, selection map[int]bool) {
	if selection == nil {
		t.DownloadAll()
		return
	}
	for i, f := range t.Files() {
		if selection[i] {
			f.Download()
		} else {
			f.Cancel()
		}
	}
}
