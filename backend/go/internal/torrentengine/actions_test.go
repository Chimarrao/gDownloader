package torrentengine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAcoesComIdInexistente(t *testing.T) {
	e := testEngineWith()
	const want = "torrent não encontrado"
	if err := e.Pause("sumiu"); err == nil || err.Error() != want {
		t.Fatalf("Pause veio %v, esperava %q", err, want)
	}
	if err := e.Resume("sumiu"); err == nil || err.Error() != want {
		t.Fatalf("Resume veio %v, esperava %q", err, want)
	}
	if err := e.Remove("sumiu", false); err == nil || err.Error() != want {
		t.Fatalf("Remove veio %v, esperava %q", err, want)
	}
	if err := e.Recheck("sumiu"); err == nil || err.Error() != want {
		t.Fatalf("Recheck veio %v, esperava %q", err, want)
	}
	if err := e.SelectFiles("sumiu", []int{0}); err == nil || err.Error() != want {
		t.Fatalf("SelectFiles veio %v, esperava %q", err, want)
	}
	peers, err := e.Peers("sumiu")
	if peers != nil || err == nil || err.Error() != want {
		t.Fatalf("Peers veio %v, %v, esperava nil e %q", peers, err, want)
	}
}

func TestPauseEResumeSemHandle(t *testing.T) {
	rec := &record{id: "abc", err: "erro antigo"}
	e := testEngineWith(rec)
	if err := e.Resume("abc"); err != nil {
		t.Fatalf("Resume devolveu erro: %v", err)
	}
	st, err := e.Get("abc")
	if err != nil {
		t.Fatalf("Get devolveu erro: %v", err)
	}
	if rec.err != "" || rec.paused || st.Error != "" || st.Paused {
		t.Fatalf("Resume deveria limpar erro e pausa: rec=%+v status=%+v", rec, st)
	}

	rec.err = "outro erro"
	if err := e.Pause("abc"); err != nil {
		t.Fatalf("Pause devolveu erro: %v", err)
	}
	st, _ = e.Get("abc")
	if !rec.paused || !st.Paused || st.Error != "outro erro" || st.Status != "error" {
		t.Fatalf("Pause deveria preservar erro e marcar pausa: rec=%+v status=%+v", rec, st)
	}
}

func TestRemoveComESemApagarArquivos(t *testing.T) {
	t.Run("apaga pasta de destino", func(t *testing.T) {
		destDir := filepath.Join(t.TempDir(), "destino")
		if err := os.MkdirAll(destDir, 0o755); err != nil {
			t.Fatalf("falha ao criar destino: %v", err)
		}
		arquivo := filepath.Join(destDir, "baixado.bin")
		if err := os.WriteFile(arquivo, []byte("dados"), 0o644); err != nil {
			t.Fatalf("falha ao criar arquivo: %v", err)
		}
		rec := &record{id: "abc", destDir: destDir}
		e := testEngineWith(rec)

		if err := e.Remove("abc", true); err != nil {
			t.Fatalf("Remove devolveu erro: %v", err)
		}
		if len(e.managed) != 0 {
			t.Fatalf("Remove deveria tirar o registro do mapa: %+v", e.managed)
		}
		if _, err := os.Stat(destDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("destDir deveria sumir com deleteFiles=true; stat err=%v", err)
		}
	})

	t.Run("preserva pasta de destino", func(t *testing.T) {
		destDir := filepath.Join(t.TempDir(), "destino")
		if err := os.MkdirAll(destDir, 0o755); err != nil {
			t.Fatalf("falha ao criar destino: %v", err)
		}
		arquivo := filepath.Join(destDir, "baixado.bin")
		if err := os.WriteFile(arquivo, []byte("dados"), 0o644); err != nil {
			t.Fatalf("falha ao criar arquivo: %v", err)
		}
		rec := &record{id: "abc", destDir: destDir}
		e := testEngineWith(rec)

		if err := e.Remove("abc", false); err != nil {
			t.Fatalf("Remove devolveu erro: %v", err)
		}
		if len(e.managed) != 0 {
			t.Fatalf("Remove deveria tirar o registro do mapa: %+v", e.managed)
		}
		if _, err := os.Stat(arquivo); err != nil {
			t.Fatalf("arquivo deveria permanecer com deleteFiles=false: %v", err)
		}
	})
}

func TestRecheckSemMetadados(t *testing.T) {
	rec := &record{id: "abc"}
	e := testEngineWith(rec)
	if err := e.Recheck("abc"); err == nil || err.Error() != "torrent ainda não tem metadados" {
		t.Fatalf("Recheck veio %v, esperava erro de metadados ausentes", err)
	}
	if rec.checking {
		t.Fatal("Recheck deveria limpar checking após falhar por falta de handle")
	}

	rec.checking = true
	if err := e.Recheck("abc"); err != nil {
		t.Fatalf("Recheck com verificação em andamento deveria ser no-op: %v", err)
	}
	if !rec.checking {
		t.Fatal("Recheck não deveria limpar checking de uma verificação já em andamento")
	}
}

func TestSelectFilesSemHandle(t *testing.T) {
	rec := &record{id: "abc"}
	e := testEngineWith(rec)
	if err := e.SelectFiles("abc", []int{2, 0, 2}); err != nil {
		t.Fatalf("SelectFiles devolveu erro: %v", err)
	}
	if len(rec.selection) != 2 || !rec.selection[0] || !rec.selection[2] || rec.selection[1] {
		t.Fatalf("seleção veio %#v, esperava somente índices 0 e 2", rec.selection)
	}
	if err := e.SelectFiles("abc", []int{}); err != nil {
		t.Fatalf("SelectFiles vazio devolveu erro: %v", err)
	}
	if rec.selection == nil || len(rec.selection) != 0 {
		t.Fatalf("seleção vazia deveria ser mapa vazio não nulo: %#v", rec.selection)
	}
}

func TestPeersSemHandleDevolveNil(t *testing.T) {
	rec := &record{id: "abc"}
	e := testEngineWith(rec)
	peers, err := e.Peers("abc")
	if err != nil {
		t.Fatalf("Peers devolveu erro: %v", err)
	}
	if peers != nil {
		t.Fatalf("Peers sem handle veio %#v, esperava nil", peers)
	}
}
