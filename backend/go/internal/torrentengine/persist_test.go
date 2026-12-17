package torrentengine

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// openTorrentTestDB abre um SQLite em memória com a tabela torrents copiada da
// migração real, usando uma única conexão para o banco :memory: ser compartilhado.
func openTorrentTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("falha ao abrir sqlite de teste: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`
		CREATE TABLE torrents (
			id                  TEXT PRIMARY KEY,
			info_hash           TEXT NOT NULL DEFAULT '',
			name                TEXT NOT NULL DEFAULT '',
			source              TEXT NOT NULL,
			source_kind         TEXT NOT NULL DEFAULT 'magnet',
			dest_dir            TEXT NOT NULL,
			tor_required        INTEGER NOT NULL DEFAULT 0,
			paused              INTEGER NOT NULL DEFAULT 0,
			file_selection_json TEXT,
			created_at          INTEGER NOT NULL,
			removed_at          INTEGER
		);
		CREATE INDEX idx_torrents_removed_at ON torrents(removed_at);`)
	if err != nil {
		t.Fatalf("falha ao criar schema de teste: %v", err)
	}
	return db
}

func TestPersistInsertELeitura(t *testing.T) {
	db := openTorrentTestDB(t)
	e := &Engine{db: db, managed: map[string]*record{}}
	rec := &record{
		id:          "t1",
		source:      "magnet:?xt=urn:btih:abc",
		sourceKind:  "magnet",
		destDir:     "/tmp/destino",
		torRequired: true,
		paused:      true,
		createdAt:   123,
		selection:   map[int]bool{0: true, 2: true, 1: false},
	}
	e.persistInsert(rec)

	items := queryPersistedTorrents(db)
	if len(items) != 1 {
		t.Fatalf("consulta veio com %d linhas, esperava 1", len(items))
	}
	got := items[0]
	if got.id != "t1" || got.source != rec.source || got.sourceKind != "magnet" ||
		got.destDir != "/tmp/destino" || !got.torRequired || !got.paused || got.createdAt != 123 {
		t.Fatalf("linha persistida veio %+v", got)
	}
	sel := decodeSelection(got.selectionJSON)
	if len(sel) != 2 || !sel[0] || !sel[2] || sel[1] {
		t.Fatalf("seleção restaurada veio %#v, esperava índices 0 e 2", sel)
	}

	var infoHash, name string
	var torReq, paused int
	if err := db.QueryRow(`SELECT info_hash, name, tor_required, paused FROM torrents WHERE id = ?`, "t1").
		Scan(&infoHash, &name, &torReq, &paused); err != nil {
		t.Fatalf("falha ao conferir colunas: %v", err)
	}
	if infoHash != "" || name != "" || torReq != 1 || paused != 1 {
		t.Fatalf("colunas vieram info_hash=%q name=%q tor_required=%d paused=%d", infoHash, name, torReq, paused)
	}
}

func TestPersistUpdatesERemocao(t *testing.T) {
	db := openTorrentTestDB(t)
	e := &Engine{db: db, managed: map[string]*record{}}
	e.persistInsert(&record{id: "t1", source: "magnet:?xt=urn:btih:abc", sourceKind: "magnet", destDir: "/tmp/d", createdAt: 5})

	e.persistPaused("t1", true)
	if items := queryPersistedTorrents(db); len(items) != 1 || !items[0].paused {
		t.Fatalf("paused=true não persistiu: %+v", items)
	}
	e.persistPaused("t1", false)
	if items := queryPersistedTorrents(db); len(items) != 1 || items[0].paused {
		t.Fatalf("paused=false não persistiu: %+v", items)
	}

	e.persistSelection("t1", map[int]bool{1: true, 3: true})
	if items := queryPersistedTorrents(db); len(items) != 1 {
		t.Fatalf("consulta após seleção veio %+v", items)
	} else if sel := decodeSelection(items[0].selectionJSON); len(sel) != 2 || !sel[1] || !sel[3] {
		t.Fatalf("seleção persistida veio %#v", sel)
	}
	e.persistSelection("t1", nil)
	if items := queryPersistedTorrents(db); len(items) != 1 || items[0].selectionJSON.Valid {
		t.Fatalf("seleção nil deveria gravar NULL: %+v", items)
	}

	e.persistRemoved("t1")
	if items := queryPersistedTorrents(db); len(items) != 0 {
		t.Fatalf("torrent removido não deveria aparecer na consulta: %+v", items)
	}
	var removedAt sql.NullInt64
	if err := db.QueryRow(`SELECT removed_at FROM torrents WHERE id = ?`, "t1").Scan(&removedAt); err != nil {
		t.Fatalf("falha ao ler removed_at: %v", err)
	}
	if !removedAt.Valid {
		t.Fatal("removed_at deveria estar preenchido após persistRemoved")
	}
}

func TestDecodeSelectionTolerante(t *testing.T) {
	cases := []struct {
		name  string
		ns    sql.NullString
		want  map[int]bool
		isNil bool
	}{
		{name: "nulo", ns: sql.NullString{}, isNil: true},
		{name: "vazio", ns: sql.NullString{String: "", Valid: true}, isNil: true},
		{name: "json inválido", ns: sql.NullString{String: "nada", Valid: true}, isNil: true},
		{name: "tipo errado", ns: sql.NullString{String: `["a"]`, Valid: true}, isNil: true},
		{name: "lista vazia", ns: sql.NullString{String: "[]", Valid: true}, want: map[int]bool{}},
		{name: "índices repetidos", ns: sql.NullString{String: "[2,0,2]", Valid: true}, want: map[int]bool{0: true, 2: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := decodeSelection(tc.ns)
			if tc.isNil {
				if got != nil {
					t.Fatalf("decodeSelection veio %#v, esperava nil", got)
				}
				return
			}
			if got == nil || len(got) != len(tc.want) {
				t.Fatalf("decodeSelection veio %#v, esperava %#v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Fatalf("decodeSelection[%d] = %v, esperava %v", k, got[k], v)
				}
			}
		})
	}
}

func TestSelectionJSON(t *testing.T) {
	if got := selectionJSON(nil); got != nil {
		t.Fatalf("selectionJSON(nil) veio %q, esperava nil", *got)
	}
	for _, sel := range []map[int]bool{{}, {1: false}} {
		got := selectionJSON(sel)
		if got == nil || *got != "[]" {
			t.Fatalf("selectionJSON(%#v) veio %v, esperava []", sel, got)
		}
	}
	got := selectionJSON(map[int]bool{2: true, 0: false, 1: true})
	if got == nil {
		t.Fatal("selectionJSON de seleção mista veio nil")
	}
	var indices []int
	if err := json.Unmarshal([]byte(*got), &indices); err != nil {
		t.Fatalf("JSON inválido %q: %v", *got, err)
	}
	if len(indices) != 2 || (indices[0] != 1 && indices[0] != 2) || (indices[1] != 1 && indices[1] != 2) {
		t.Fatalf("índices serializados vieram %v, esperava 1 e 2", indices)
	}
}

func TestBoolToInt(t *testing.T) {
	if boolToInt(true) != 1 || boolToInt(false) != 0 {
		t.Fatalf("boolToInt veio true=%d false=%d", boolToInt(true), boolToInt(false))
	}
}

func TestPersistenciaComDBnilNaoFazNada(t *testing.T) {
	e := &Engine{}
	rec := &record{id: "t1", selection: map[int]bool{0: true}, createdAt: 1}
	e.persistInsert(rec)
	e.persistPaused("t1", true)
	e.persistSelection("t1", rec.selection)
	e.persistRemoved("t1")
	e.LoadPersisted()
}

func TestQueryPersistedComErroDeSchemaDevolveNil(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("falha ao abrir sqlite de teste: %v", err)
	}
	defer db.Close()
	if items := queryPersistedTorrents(db); items != nil {
		t.Fatalf("consulta sem tabela deveria devolver nil, veio %+v", items)
	}
}

func TestLoadPersistedIgnoraFonteInvalida(t *testing.T) {
	db := openTorrentTestDB(t)
	e := &Engine{db: db, managed: map[string]*record{}}
	e.persistInsert(&record{
		id:         "quebrado",
		source:     "/caminho/que/nao/existe.torrent",
		sourceKind: "file",
		destDir:    t.TempDir(),
		createdAt:  77,
	})
	e.LoadPersisted()
	if len(e.managed) != 0 {
		t.Fatalf("torrent com fonte inválida não deveria entrar no catálogo: %+v", e.managed)
	}
}

func TestQueryPersistedIgnoraLinhaInvalida(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("falha ao abrir sqlite de teste: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE torrents (
		id TEXT, source TEXT, source_kind TEXT, dest_dir TEXT,
		tor_required INTEGER, paused INTEGER, file_selection_json TEXT, created_at INTEGER,
		removed_at INTEGER)`)
	if err != nil {
		t.Fatalf("falha ao criar schema reduzido: %v", err)
	}
	_, err = db.Exec(`INSERT INTO torrents (id, source, source_kind, dest_dir, tor_required, paused, file_selection_json, created_at, removed_at)
		VALUES ('ok', 'magnet:?xt=urn:btih:abc', 'magnet', '/tmp/d', 0, 1, NULL, 9, NULL)`)
	if err != nil {
		t.Fatalf("falha ao inserir linha válida: %v", err)
	}
	_, err = db.Exec(`INSERT INTO torrents (id, source, source_kind, dest_dir, tor_required, paused, file_selection_json, created_at, removed_at)
		VALUES (NULL, 'x', 'file', '/tmp/x', 0, 0, NULL, 1, NULL)`)
	if err != nil {
		t.Fatalf("falha ao inserir linha inválida: %v", err)
	}
	items := queryPersistedTorrents(db)
	if len(items) != 1 || items[0].id != "ok" || !items[0].paused {
		t.Fatalf("consulta deveria pular a linha com id NULL e manter a válida: %+v", items)
	}
	if strings.TrimSpace(items[0].source) != "magnet:?xt=urn:btih:abc" {
		t.Fatalf("fonte veio %q", items[0].source)
	}
}
