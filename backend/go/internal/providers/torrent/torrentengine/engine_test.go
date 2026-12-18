package torrentengine

import (
	"testing"
)

// testEngineWith monta um Engine sem NewEngine/sampler nem banco, com o mapa
// de registros já populado, para os testes exercitarem só a lógica pedida.
func testEngineWith(recs ...*record) *Engine {
	e := &Engine{managed: make(map[string]*record, len(recs))}
	for _, rec := range recs {
		e.managed[rec.id] = rec
	}
	return e
}

func TestAddValidaFonteEPasta(t *testing.T) {
	e := testEngineWith()
	if _, err := e.Add("   ", "/tmp", false); err == nil || err.Error() != "fonte do torrent vazia" {
		t.Fatalf("fonte vazia veio %v, esperava erro específico", err)
	}
	if _, err := e.Add("magnet:?xt=urn:btih:abc", "", false); err == nil || err.Error() != "pasta de destino vazia" {
		t.Fatalf("pasta vazia veio %v, esperava erro específico", err)
	}
	if len(e.managed) != 0 {
		t.Fatalf("validação não deveria registrar torrent; managed=%d", len(e.managed))
	}
}

func TestGetListEInexistente(t *testing.T) {
	e := testEngineWith()
	if _, err := e.Get("sumiu"); err == nil || err.Error() != "torrent não encontrado" {
		t.Fatalf("Get inexistente veio %v, esperava erro padrão", err)
	}
	if got := e.List(); got == nil || len(got) != 0 {
		t.Fatalf("List vazio veio %#v, esperava slice vazio não nulo", got)
	}
}

func TestGetEListComTorrentSemMetadados(t *testing.T) {
	rec := &record{
		id:          "abc",
		source:      "magnet:?xt=urn:btih:abc",
		sourceKind:  "magnet",
		destDir:     "/tmp/destino",
		torRequired: true,
		paused:      true,
		checking:    true,
		createdAt:   1234,
		err:         "falha ao restaurar",
		downBps:     10,
		upBps:       2,
	}
	e := testEngineWith(rec)
	st, err := e.Get("abc")
	if err != nil {
		t.Fatalf("Get devolveu erro: %v", err)
	}
	if st.ID != "abc" || st.Source != rec.source || st.SourceKind != "magnet" ||
		st.DestDir != "/tmp/destino" || !st.TorRequired || !st.Paused || !st.Checking ||
		st.CreatedAt != 1234 || st.Error != "falha ao restaurar" ||
		st.DownloadBps != 10 || st.UploadBps != 2 {
		t.Fatalf("status não preservou os campos do record: %+v", st)
	}
	if st.Status != "error" {
		t.Fatalf("status veio %q, esperava error para torrent sem handle", st.Status)
	}
	if st.InfoHash != "" || st.Name != "" || st.TotalBytes != 0 || st.Files != nil {
		t.Fatalf("status de torrent sem handle não deveria preencher metadados: %+v", st)
	}

	list := e.List()
	if len(list) != 1 || list[0].ID != "abc" || list[0].Status != "error" {
		t.Fatalf("List veio %+v, esperava o único torrent em error", list)
	}
}

func TestFillPendingStatus(t *testing.T) {
	rec := &record{source: "  magnet:?xt=urn:btih:abc  "}
	st := baseStatus(rec)
	fillPendingStatus(st, rec)
	if st.Name != "magnet:?xt=urn:btih:abc" {
		t.Fatalf("Nome veio %q, esperava fonte sem espaços", st.Name)
	}
	if st.Status != "fetching_metadata" {
		t.Fatalf("Status veio %q, esperava fetching_metadata", st.Status)
	}

	rec.err = "tempo esgotado esperando metadados do torrent (sem peers?)"
	st = baseStatus(rec)
	fillPendingStatus(st, rec)
	if st.Status != "error" {
		t.Fatalf("Status veio %q, esperava error quando há erro", st.Status)
	}
	if st.Error != rec.err {
		t.Fatalf("Error veio %q, esperava %q", st.Error, rec.err)
	}
}

func TestReadyStatusRespeitaPrecedencia(t *testing.T) {
	cases := []struct {
		name string
		rec  *record
		st   *TorrentStatus
		want string
	}{
		{name: "erro vence tudo", rec: &record{err: "x", checking: true, paused: true}, st: &TorrentStatus{TotalBytes: 10, BytesCompleted: 10}, want: "error"},
		{name: "checking vence pausa", rec: &record{checking: true, paused: true}, st: &TorrentStatus{}, want: "checking"},
		{name: "pausa vence conclusão", rec: &record{paused: true}, st: &TorrentStatus{TotalBytes: 10, BytesCompleted: 10}, want: "paused"},
		{name: "concluído semeia", rec: &record{}, st: &TorrentStatus{TotalBytes: 10, BytesCompleted: 10}, want: "seeding"},
		{name: "excedeu total semeia", rec: &record{}, st: &TorrentStatus{TotalBytes: 10, BytesCompleted: 12}, want: "seeding"},
		{name: "parcial baixa", rec: &record{}, st: &TorrentStatus{TotalBytes: 10, BytesCompleted: 9}, want: "downloading"},
		{name: "total zero baixa", rec: &record{}, st: &TorrentStatus{}, want: "downloading"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := readyStatus(tc.rec, tc.st); got != tc.want {
				t.Fatalf("readyStatus veio %q, esperava %q", got, tc.want)
			}
		})
	}
}
