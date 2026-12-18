package torrentengine

import (
	"database/sql"
	"encoding/json"
	"log"
	"time"
)

// persistInsert grava a linha inicial em torrents (id, origem, destino, flags,
// seleção e created_at); falhas de banco são logadas sem interromper o download
// que já está rodando na biblioteca.
func (e *Engine) persistInsert(rec *record) {
	if e.db == nil {
		return
	}
	selJSON := selectionJSON(rec.selection)
	_, err := e.db.Exec(
		`INSERT INTO torrents (id, info_hash, name, source, source_kind, dest_dir, tor_required, paused, file_selection_json, created_at)
		 VALUES (?, '', '', ?, ?, ?, ?, ?, ?, ?)`,
		rec.id, rec.source, rec.sourceKind, rec.destDir, boolToInt(rec.torRequired), boolToInt(rec.paused), selJSON, rec.createdAt,
	)
	if err != nil {
		log.Printf("torrentengine: falha ao persistir torrent %s: %v", rec.id, err)
	}
}

// persistPaused atualiza a coluna paused no SQLite para que o estado de pausa
// sobreviva a um reinício do daemon.
func (e *Engine) persistPaused(id string, paused bool) {
	if e.db == nil {
		return
	}
	if _, err := e.db.Exec(`UPDATE torrents SET paused = ? WHERE id = ?`, boolToInt(paused), id); err != nil {
		log.Printf("torrentengine: falha ao persistir pause de %s: %v", id, err)
	}
}

// persistSelection salva a lista JSON de índices escolhidos pelo usuário; uma
// seleção nil vira NULL no banco, o que na restauração significa "todos".
func (e *Engine) persistSelection(id string, sel map[int]bool) {
	if e.db == nil {
		return
	}
	if _, err := e.db.Exec(`UPDATE torrents SET file_selection_json = ? WHERE id = ?`, selectionJSON(sel), id); err != nil {
		log.Printf("torrentengine: falha ao persistir seleção de %s: %v", id, err)
	}
}

// persistRemoved marca removed_at com o horário atual em vez de apagar a linha,
// mantendo o registro histórico fora da restauração.
func (e *Engine) persistRemoved(id string) {
	if e.db == nil {
		return
	}
	if _, err := e.db.Exec(`UPDATE torrents SET removed_at = ? WHERE id = ?`, time.Now().Unix(), id); err != nil {
		log.Printf("torrentengine: falha ao persistir remoção de %s: %v", id, err)
	}
}

// selectionJSON serializa os índices marcados como um array JSON de inteiros;
// nil representa a ausência de filtro (todos os arquivos) e vira NULL no banco.
func selectionJSON(sel map[int]bool) *string {
	if sel == nil {
		return nil
	}
	indices := make([]int, 0, len(sel))
	for i, v := range sel {
		if v {
			indices = append(indices, i)
		}
	}
	b, err := json.Marshal(indices)
	if err != nil {
		return nil
	}
	s := string(b)
	return &s
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// persistedTorrent é a forma intermediária da linha lida da tabela torrents,
// já com os inteiros 0/1 convertidos para bool antes de virar record.
type persistedTorrent struct {
	id            string
	source        string
	sourceKind    string
	destDir       string
	torRequired   bool
	paused        bool
	selectionJSON sql.NullString
	createdAt     int64
}

// queryPersistedTorrents lê todas as linhas não removidas da tabela torrents;
// erro na consulta é logado e devolve nil, e linhas que não convertem são
// puladas para não impedir a restauração das demais.
func queryPersistedTorrents(db *sql.DB) []persistedTorrent {
	rows, err := db.Query(`SELECT id, source, source_kind, dest_dir, tor_required, paused, file_selection_json, created_at
	                          FROM torrents WHERE removed_at IS NULL`)
	if err != nil {
		log.Printf("torrentengine: falha ao carregar torrents persistidos: %v", err)
		return nil
	}
	defer rows.Close()

	var items []persistedTorrent
	for rows.Next() {
		var s persistedTorrent
		var torReq, paused int
		if err := rows.Scan(&s.id, &s.source, &s.sourceKind, &s.destDir, &torReq, &paused, &s.selectionJSON, &s.createdAt); err != nil {
			continue
		}
		s.torRequired = torReq != 0
		s.paused = paused != 0
		items = append(items, s)
	}
	return items
}

// decodeSelection reconstitui a seleção salva em JSON; NULL, vazio ou JSON
// inválido vira nil (todos os arquivos), preservando o formato tolerante da
// restauração.
func decodeSelection(ns sql.NullString) map[int]bool {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	var indices []int
	if err := json.Unmarshal([]byte(ns.String), &indices); err != nil {
		return nil
	}
	selection := make(map[int]bool, len(indices))
	for _, i := range indices {
		selection[i] = true
	}
	return selection
}

// LoadPersisted recarrega, na inicialização, todos os torrents ainda não removidos
// (dest_dir, fonte, tor_required, paused, seleção de arquivos) e os reinicia. Pastas
// com dados parciais já no disco são reconferidas automaticamente pela lib (hash
// check) via storage.NewFileWithCompletion.
func (e *Engine) LoadPersisted() {
	if e.db == nil {
		return
	}
	for _, s := range queryPersistedTorrents(e.db) {
		selection := decodeSelection(s.selectionJSON)
		rec, err := e.startTorrent(s.id, s.source, s.destDir, s.torRequired, s.paused, selection)
		if err != nil {
			log.Printf("torrentengine: falha ao restaurar torrent %s: %v", s.id, err)
			continue
		}
		rec.createdAt = s.createdAt
		e.mu.Lock()
		e.managed[s.id] = rec
		e.mu.Unlock()
	}
}
