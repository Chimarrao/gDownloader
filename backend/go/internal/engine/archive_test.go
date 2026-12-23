package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// archiveFake imita o archive.org: /metadata/<item> lista os arquivos e /download/<item>/<arquivo>
// entrega os bytes (com Range). O item tem dois originais, um derivado e os arquivos internos.
func archiveFake(t *testing.T, contents map[string][]byte) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/metadata/demo":
			files := []map[string]any{
				{"name": "filme.bin", "size": len(contents["filme.bin"]), "source": "original", "format": "Binary"},
				{"name": "legenda pt.srt", "size": len(contents["legenda pt.srt"]), "source": "original", "format": "SubRip"},
				{"name": "filme.mp4", "size": "999", "source": "derivative"},
				{"name": "demo_meta.xml", "size": "10", "source": "original"},
				{"name": "__ia_thumb.jpg", "size": "10", "source": "original"},
				{"name": "pasta/", "size": "0", "source": "original"},
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"files": files})
		case strings.HasPrefix(r.URL.Path, "/download/demo/"):
			name := strings.TrimPrefix(r.URL.Path, "/download/demo/")
			data, found := contents[name]
			if !found {
				http.NotFound(w, r)
				return
			}
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func archiveContents() map[string][]byte {
	return map[string][]byte{"filme.bin": teraboxContent(200_000, 1), "legenda pt.srt": []byte("1\n00:00:01,000 --> 00:00:02,000\nOi\n")}
}

// O item vira pasta só com os originais (sem derivado, sem arquivos internos), e cada arquivo
// baixa com o nome certo (inclusive com espaço).
func TestArchiveItemBaixaSoOsOriginais(t *testing.T) {
	contents := archiveContents()
	server := archiveFake(t, contents)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("archive.org", server.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: "https://archive.org/download/demo", DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if item.Provider != "Internet Archive" || !item.IsFolder || item.Filename != "demo" || len(item.Children) != 2 {
		t.Fatalf("item: provider=%s pasta=%v nome=%s filhos=%d", item.Provider, item.IsFolder, item.Filename, len(item.Children))
	}
	if !strings.HasPrefix(item.IdentityKey, "internetarchive::") || !strings.HasSuffix(item.IdentityKey, "::folder::") {
		t.Fatalf("identidade: %s", item.IdentityKey)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	for name, want := range contents {
		data, err := os.ReadFile(filepath.Join(got.DestPath, name))
		if err != nil || !bytes.Equal(data, want) {
			t.Errorf("%s: erro %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(got.DestPath, "filme.mp4")); !os.IsNotExist(err) {
		t.Errorf("o derivado não deveria ter sido baixado: %v", err)
	}
}

func TestArchiveItemBaixaSoOArquivoMarcado(t *testing.T) {
	contents := archiveContents()
	server := archiveFake(t, contents)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("archive.org", server.URL)
	marked := server.URL + "/download/demo/legenda%20pt.srt"
	item, err := service.Add(context.Background(), AddRequest{URL: "https://archive.org/download/demo", DestDir: t.TempDir(), SelectedChildren: []string{marked}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if _, err := os.Stat(filepath.Join(got.DestPath, "filme.bin")); !os.IsNotExist(err) {
		t.Fatalf("o filme não foi marcado: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(got.DestPath, "legenda pt.srt")); err != nil || !bytes.Equal(data, contents["legenda pt.srt"]) {
		t.Fatalf("legenda: erro %v", err)
	}
}

func TestArchiveSelecaoQueNaoCasaFalha(t *testing.T) {
	server := archiveFake(t, archiveContents())
	service := New(openEngineDB(t), 1)
	service.setAPIBase("archive.org", server.URL)
	_, err := service.Add(context.Background(), AddRequest{URL: "https://archive.org/download/demo", DestDir: t.TempDir(), SelectedChildren: []string{"https://archive.org/download/demo/nao-existe"}})
	if err == nil || !strings.Contains(err.Error(), "Nenhum arquivo selecionado disponível no Internet Archive") {
		t.Fatalf("erro = %v", err)
	}
}

// Link de arquivo: download único, com o nome decodificado e retomada do meio.
func TestArchiveArquivoUnicoRetomaDoMeio(t *testing.T) {
	contents := archiveContents()
	server := archiveFake(t, contents)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("archive.org", server.URL)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "filme.bin"), contents["filme.bin"][:50_001], 0o644); err != nil {
		t.Fatal(err)
	}
	item, err := service.Add(context.Background(), AddRequest{URL: "https://archive.org/download/demo/filme.bin", DestDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if item.IsFolder || item.Filename != "filme.bin" || item.Size != uint64(len(contents["filme.bin"])) {
		t.Fatalf("item: pasta=%v nome=%s tamanho=%d", item.IsFolder, item.Filename, item.Size)
	}
	waitStatus(t, service, item.ID, "complete")
	if data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath); err != nil || !bytes.Equal(data, contents["filme.bin"]) {
		t.Fatalf("arquivo retomado difere (erro %v)", err)
	}
}

func TestArchiveArquivoQueNaoExisteDaErro(t *testing.T) {
	server := archiveFake(t, archiveContents())
	service := New(openEngineDB(t), 1)
	service.setAPIBase("archive.org", server.URL)
	_, err := service.Add(context.Background(), AddRequest{URL: "https://archive.org/download/demo/outro.zip", DestDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "Arquivo não encontrado no item do Internet Archive") {
		t.Fatalf("erro = %v", err)
	}
}
