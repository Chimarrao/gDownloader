package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPCloudPastaBaixaArquivoESubpasta(t *testing.T) {
	var apiHits atomic.Int32
	server := pcloudServer(t, &apiHits)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("u.pcloud.link", server.URL)
	raw := "https://u.pcloud.link/publink/show?code=CODE1"
	item, err := service.Add(context.Background(), AddRequest{URL: raw, DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "pCloud" || got.Filename != "Album" {
		t.Fatalf("item: %+v", got)
	}
	if got.IdentityKey != "pcloud::"+raw+"::folder::" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	a, err := os.ReadFile(got.DestPath + "/a.bin")
	if err != nil || string(a) != "aaaa" {
		t.Fatalf("a.bin = %q (%v)", a, err)
	}
	b, err := os.ReadFile(got.DestPath + "/extra/b.bin")
	if err != nil || string(b) != "bbbb" {
		t.Fatalf("b.bin = %q (%v)", b, err)
	}
	if apiHits.Load() != 2 {
		t.Fatalf("getpublinkdownload foi chamado %d vezes, esperava 2", apiHits.Load())
	}
}

func TestPCloudPastaBaixaSoOMarcado(t *testing.T) {
	server := pcloudServer(t, nil)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("u.pcloud.link", server.URL)
	raw := "https://u.pcloud.link/publink/show?code=CODE1"
	item, err := service.Add(context.Background(), AddRequest{
		URL: raw, DestDir: t.TempDir(), SelectedChildren: []string{"102"},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.IdentityKey != "pcloud::"+raw+"::folder::102" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	if _, err := os.Stat(got.DestPath + "/a.bin"); !os.IsNotExist(err) {
		t.Fatalf("a.bin não devia existir: %v", err)
	}
	body, err := os.ReadFile(got.DestPath + "/extra/b.bin")
	if err != nil || string(body) != "bbbb" {
		t.Fatalf("b.bin = %q (%v)", body, err)
	}
}

func TestPCloudSelecaoQueNaoCasaFalha(t *testing.T) {
	server := pcloudServer(t, nil)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("u.pcloud.link", server.URL)
	_, err := service.Add(context.Background(), AddRequest{
		URL: "https://u.pcloud.link/publink/show?code=CODE1", DestDir: t.TempDir(),
		SelectedChildren: []string{"999"},
	})
	if err == nil || !strings.Contains(err.Error(), "pasta do pCloud vazia ou sem arquivos selecionados") {
		t.Fatalf("erro = %v", err)
	}
}

func pcloudServer(t *testing.T, apiHits *atomic.Int32) *httptest.Server {
	t.Helper()
	page := `<html><script>var publinkData = {"result":0,"metadata":{"name":"Album","isfolder":true,"contents":[{"name":"a.bin","isfolder":false,"fileid":101,"size":4},{"name":"extra","isfolder":true,"contents":[{"name":"b.bin","isfolder":false,"fileid":102,"size":4}]}]}};</script></html>`
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/publink/show":
			_, _ = w.Write([]byte(page))
		case "/getpublinkdownload":
			if apiHits != nil {
				apiHits.Add(1)
			}
			host := strings.TrimPrefix(server.URL, "http://")
			fileID := r.URL.Query().Get("fileid")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": 0, "hosts": []string{host}, "path": "/pcloud-bytes/" + fileID,
			})
		case "/pcloud-bytes/101":
			_, _ = w.Write([]byte("aaaa"))
		case "/pcloud-bytes/102":
			_, _ = w.Write([]byte("bbbb"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}
