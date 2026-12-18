package torrentengine

import (
	"errors"
	"strings"

	"github.com/anacrolix/torrent"
)

// get devolve o registro gerenciado pelo id ou o erro "torrent não encontrado"
// usado pelos handlers HTTP para responder 404 sem distinguir remoção e id inválido.
func (e *Engine) get(id string) (*record, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rec, ok := e.managed[id]
	if !ok {
		return nil, errors.New("torrent não encontrado")
	}
	return rec, nil
}

// List devolve o status de todos os torrents gerenciados; copia os registros sob
// e.mu e só depois monta cada status, para não segurar o lock global durante I/O.
func (e *Engine) List() []*TorrentStatus {
	recs := e.snapshotRecords()
	out := make([]*TorrentStatus, 0, len(recs))
	for _, r := range recs {
		out = append(out, e.statusOf(r))
	}
	return out
}

// Get devolve o status de um torrent específico ou o mesmo erro de get quando o
// id não está no catálogo em memória.
func (e *Engine) Get(id string) (*TorrentStatus, error) {
	rec, err := e.get(id)
	if err != nil {
		return nil, err
	}
	return e.statusOf(rec), nil
}

// snapshotRecords tira uma foto dos registros sob e.mu para que List e o sampler
// percorram o mapa sem mantê-lo travado enquanto chamam a biblioteca de torrents.
func (e *Engine) snapshotRecords() []*record {
	e.mu.Lock()
	defer e.mu.Unlock()
	recs := make([]*record, 0, len(e.managed))
	for _, r := range e.managed {
		recs = append(recs, r)
	}
	return recs
}

// statusOf monta o retrato JSON de um registro sob rec.mu: preenche os dados
// básicos, o info hash e delega para o ramo de metadados prontos ou pendentes.
// Sem handle de torrent, o estado fica imediatamente "error" com o erro salvo.
func (e *Engine) statusOf(rec *record) *TorrentStatus {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	st := baseStatus(rec)
	t := rec.t
	if t == nil {
		st.Status = "error"
		return st
	}
	st.InfoHash = t.InfoHash().HexString()

	select {
	case <-t.GotInfo():
		fillReadyStatus(st, rec, t)
	default:
		fillPendingStatus(st, rec)
	}
	return st
}

// baseStatus preenche os campos que independem de metadados: identificação,
// origem, pasta, flags persistidas, erro corrente e as últimas taxas medidas.
func baseStatus(rec *record) *TorrentStatus {
	return &TorrentStatus{
		ID:          rec.id,
		Source:      rec.source,
		SourceKind:  rec.sourceKind,
		DestDir:     rec.destDir,
		TorRequired: rec.torRequired,
		Paused:      rec.paused,
		Checking:    rec.checking,
		CreatedAt:   rec.createdAt,
		Error:       rec.err,
		DownloadBps: rec.downBps,
		UploadBps:   rec.upBps,
	}
}

// fillReadyStatus completa o status quando GotInfo já chegou: tamanho, progresso,
// peers e arquivos vêm da biblioteca, e o estado respeita a precedência
// erro > checking > paused > seeding > downloading.
func fillReadyStatus(st *TorrentStatus, rec *record, t *torrent.Torrent) {
	st.Name = t.Name()
	st.TotalBytes = t.Length()
	st.BytesCompleted = t.BytesCompleted()
	if st.TotalBytes > 0 {
		st.Progress = float64(st.BytesCompleted) / float64(st.TotalBytes)
	}
	gauges := t.Stats().TorrentGauges
	st.NumPeers = gauges.ActivePeers
	st.NumSeeds = gauges.ConnectedSeeders
	st.Files = fileStatuses(t.Files(), rec.selection)
	st.Status = readyStatus(rec, st)
}

// fillPendingStatus cobre o período antes dos metadados: mostra a fonte como
// nome provisório e reporta error se já houver erro (ex.: timeout), ou
// fetching_metadata enquanto ainda pode chegar o GotInfo.
func fillPendingStatus(st *TorrentStatus, rec *record) {
	st.Name = strings.TrimSpace(rec.source)
	if rec.err != "" {
		st.Status = "error"
	} else {
		st.Status = "fetching_metadata"
	}
}

// fileStatuses converte os arquivos da biblioteca no formato da interface; uma
// seleção nil significa todos marcados, e índices ausentes do mapa ficam fora.
func fileStatuses(files []*torrent.File, selection map[int]bool) []FileStatus {
	out := make([]FileStatus, 0, len(files))
	for i, f := range files {
		selected := selection == nil || selection[i]
		out = append(out, FileStatus{
			Index:          i,
			Path:           f.Path(),
			Size:           f.Length(),
			BytesCompleted: f.BytesCompleted(),
			Selected:       selected,
		})
	}
	return out
}

// readyStatus decide o rótulo de estado de um torrent com metadados: erro
// explícito vence; depois vêm verificação, pausa, conclusão total e download.
func readyStatus(rec *record, st *TorrentStatus) string {
	switch {
	case rec.err != "":
		return "error"
	case rec.checking:
		return "checking"
	case rec.paused:
		return "paused"
	case st.TotalBytes > 0 && st.BytesCompleted >= st.TotalBytes:
		return "seeding"
	default:
		return "downloading"
	}
}
