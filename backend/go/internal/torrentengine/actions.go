package torrentengine

import (
	"context"
	"errors"
	"log"
	"os"

	"github.com/anacrolix/torrent"
)

// Pause marca o registro como pausado, corta o download de dados no handle já
// existente e persiste a flag; com id desconhecido devolve o erro de get sem
// alterar nada.
func (e *Engine) Pause(id string) error {
	rec, err := e.get(id)
	if err != nil {
		return err
	}
	rec.mu.Lock()
	rec.paused = true
	t := rec.t
	rec.mu.Unlock()
	if t != nil {
		t.DisallowDataDownload()
	}
	e.persistPaused(id, true)
	return nil
}

// Resume tira a pausa, limpa o último erro e reabre o download de dados; a
// alteração é persistida para que o torrent volte ativo após reiniciar o daemon.
func (e *Engine) Resume(id string) error {
	rec, err := e.get(id)
	if err != nil {
		return err
	}
	rec.mu.Lock()
	rec.paused = false
	rec.err = ""
	t := rec.t
	rec.mu.Unlock()
	if t != nil {
		t.AllowDataDownload()
	}
	e.persistPaused(id, false)
	return nil
}

// Remove tira o torrent do catálogo, solta o handle (Drop) e marca removed_at;
// deleteFiles apaga a destDir inteira, como o checkbox "apagar arquivos" pede.
func (e *Engine) Remove(id string, deleteFiles bool) error {
	rec, err := e.get(id)
	if err != nil {
		return err
	}
	rec.mu.Lock()
	t := rec.t
	destDir := rec.destDir
	rec.mu.Unlock()

	if t != nil {
		t.Drop()
	}
	e.mu.Lock()
	delete(e.managed, id)
	e.mu.Unlock()
	e.persistRemoved(id)

	if deleteFiles {
		if err := os.RemoveAll(destDir); err != nil {
			log.Printf("torrentengine: falha ao apagar %s: %v", destDir, err)
		}
	}
	return nil
}

// Recheck dispara uma reverificação dos dados no disco em background; a flag
// checking evita duas verificações simultâneas e some quando o Verify termina.
// Torrents ainda sem metadados devolvem erro em vez de iniciar a rotina.
func (e *Engine) Recheck(id string) error {
	rec, err := e.get(id)
	if err != nil {
		return err
	}
	rec.mu.Lock()
	if rec.checking {
		rec.mu.Unlock()
		return nil
	}
	rec.checking = true
	t := rec.t
	rec.mu.Unlock()
	if t == nil {
		rec.mu.Lock()
		rec.checking = false
		rec.mu.Unlock()
		return errors.New("torrent ainda não tem metadados")
	}
	go verifyInBackground(rec, t)
	return nil
}

// verifyInBackground roda VerifyDataContext no handle e, ao final (com ou sem
// erro), limpa checking para que a interface volte a mostrar o estado normal.
func verifyInBackground(rec *record, t *torrent.Torrent) {
	_ = t.VerifyDataContext(context.Background())
	rec.mu.Lock()
	rec.checking = false
	rec.mu.Unlock()
}

// SelectFiles grava os índices escolhidos (mapa índice->true), aplica a seleção
// na hora se os metadados já existirem e persiste o JSON mesmo antes do GotInfo,
// para que LoadPersisted restaure a escolha do usuário.
func (e *Engine) SelectFiles(id string, indices []int) error {
	rec, err := e.get(id)
	if err != nil {
		return err
	}
	rec.mu.Lock()
	sel := make(map[int]bool, len(indices))
	for _, i := range indices {
		sel[i] = true
	}
	rec.selection = sel
	t := rec.t
	rec.mu.Unlock()
	if t != nil {
		select {
		case <-t.GotInfo():
			applySelectionLocked(t, sel)
		default:
		}
	}
	e.persistSelection(id, sel)
	return nil
}

// Peers monta a lista de conexões ativas com endereço, cliente, descoberta, taxa
// e percentual de peças; torrent sem handle devolve slice nulo sem erro.
func (e *Engine) Peers(id string) ([]PeerStatus, error) {
	rec, err := e.get(id)
	if err != nil {
		return nil, err
	}
	rec.mu.Lock()
	t := rec.t
	rec.mu.Unlock()
	if t == nil {
		return nil, nil
	}
	conns := t.PeerConns()
	out := make([]PeerStatus, 0, len(conns))
	numPieces := t.NumPieces()
	for _, pc := range conns {
		stats := pc.Peer.Stats()
		percent := 0.0
		if numPieces > 0 {
			percent = float64(stats.RemotePieceCount) / float64(numPieces) * 100
		}
		clientName, _ := pc.PeerClientName.Load().(string)
		out = append(out, PeerStatus{
			Address:       pc.RemoteAddr.String(),
			ClientName:    clientName,
			Source:        string(pc.Discovery),
			DownloadBps:   stats.DownloadRate,
			PieceCount:    stats.RemotePieceCount,
			PercentPieces: percent,
		})
	}
	return out, nil
}
