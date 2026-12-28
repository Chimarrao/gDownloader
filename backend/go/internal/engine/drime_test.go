package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// drimeFake imita o app.drime.cloud: a lista da pasta em duas páginas (com uma subpasta no meio),
// e os arquivos em /api/v1/file-entries/<id>?shareable_link=<hash do link, não o id numérico 77>, com Range.
func drimeFake(t *testing.T, folder bool, contents map[int][]byte) *httptest.Server {
	t.Helper()
	names := map[int]string{11: "um.bin", 12: "dois.bin", 13: "três com espaço.bin"}
	var shareHash atomic.Value
	shareHash.Store("")
	entry := func(id int) map[string]any {
		return map[string]any{"id": id, "name": names[id], "file_size": len(contents[id]), "mime": "application/octet-stream", "type": "file"}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/shareable-links/"):
			shareHash.Store(strings.TrimPrefix(r.URL.Path, "/api/v1/shareable-links/"))
			link := map[string]any{"id": 77, "entry": entry(11)}
			reply := map[string]any{"link": link}
			if folder {
				link["entry"] = map[string]any{"id": 1, "name": "Pasta Drime", "type": "folder"}
				page := 1
				if r.URL.Query().Get("page") == "2" {
					page = 2
				}
				data := []map[string]any{entry(11), {"id": 99, "name": "subpasta", "type": "folder"}}
				if page == 2 {
					data = []map[string]any{entry(12), entry(13)}
				}
				reply["folderChildren"] = map[string]any{"last_page": 2, "data": data}
			}
			_ = json.NewEncoder(w).Encode(reply)
		case strings.HasPrefix(r.URL.Path, "/api/v1/file-entries/"):
			id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/api/v1/file-entries/"))
			if r.URL.Query().Get("shareable_link") != shareHash.Load() || contents[id] == nil {
				http.Error(w, "negado", http.StatusForbidden)
				return
			}
			http.ServeContent(w, r, names[id], time.Time{}, bytes.NewReader(contents[id]))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func drimeContents() map[int][]byte {
	return map[int][]byte{11: teraboxContent(90_000, 1), 12: teraboxContent(40_000, 2), 13: []byte("três")}
}

func TestDrimePastaBaixaOsArquivosSemSubpastas(t *testing.T) {
	contents := drimeContents()
	server := drimeFake(t, true, contents)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("drime", server.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: "https://dri.me/AbCd1234", DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if item.Provider != "Drime" || !item.IsFolder || item.Filename != "Pasta Drime" || len(item.Children) != 3 {
		t.Fatalf("item: provider=%s pasta=%v nome=%s filhos=%d", item.Provider, item.IsFolder, item.Filename, len(item.Children))
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	for id, name := range map[int]string{11: "um.bin", 12: "dois.bin", 13: "três com espaço.bin"} {
		data, err := os.ReadFile(filepath.Join(got.DestPath, name))
		if err != nil || !bytes.Equal(data, contents[id]) {
			t.Errorf("%s: erro %v", name, err)
		}
	}
}

func TestDrimePastaBaixaSoOMarcado(t *testing.T) {
	contents := drimeContents()
	server := drimeFake(t, true, contents)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("drime", server.URL)
	marked := fmt.Sprintf("https://app.drime.cloud/api/v1/file-entries/%d", 12)
	item, err := service.Add(context.Background(), AddRequest{URL: "https://app.drime.cloud/drive/s/AbCd1234", DestDir: t.TempDir(), SelectedChildren: []string{marked}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if _, err := os.Stat(filepath.Join(got.DestPath, "um.bin")); !os.IsNotExist(err) {
		t.Fatalf("um.bin não foi marcado: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(got.DestPath, "dois.bin")); err != nil || !bytes.Equal(data, contents[12]) {
		t.Fatalf("dois.bin: erro %v", err)
	}
}

func TestDrimeSelecaoQueNaoCasaFalha(t *testing.T) {
	server := drimeFake(t, true, drimeContents())
	service := New(openEngineDB(t), 1)
	service.setAPIBase("drime", server.URL)
	_, err := service.Add(context.Background(), AddRequest{URL: "https://dri.me/AbCd1234", DestDir: t.TempDir(), SelectedChildren: []string{"https://app.drime.cloud/api/v1/file-entries/999"}})
	if err == nil || !strings.Contains(err.Error(), "Pasta do Drime vazia ou sem arquivos acessíveis") {
		t.Fatalf("erro = %v", err)
	}
}

// Arquivo único: baixa com o id do compartilhamento na URL (sem ele o servidor nega) e retoma do meio.
func TestDrimeArquivoUnicoRetomaDoMeio(t *testing.T) {
	contents := drimeContents()
	server := drimeFake(t, false, contents)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("drime", server.URL)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "um.bin"), contents[11][:30_001], 0o644); err != nil {
		t.Fatal(err)
	}
	item, err := service.Add(context.Background(), AddRequest{URL: "https://dri.me/AbCd1234", DestDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if item.IsFolder || item.Filename != "um.bin" || item.Size != uint64(len(contents[11])) {
		t.Fatalf("item: pasta=%v nome=%s tamanho=%d", item.IsFolder, item.Filename, item.Size)
	}
	waitStatus(t, service, item.ID, "complete")
	if data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath); err != nil || !bytes.Equal(data, contents[11]) {
		t.Fatalf("arquivo retomado difere (erro %v)", err)
	}
}
