package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMediaFireBaixaArquivoPeloBotao(t *testing.T) {
	payload := []byte("mediafire-ok")
	var pages atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/file/abc/foto.bin":
			pages.Add(1)
			fmt.Fprintf(w, `<a id="downloadButton" href="http://%s/bytes">baixar</a>`, r.Host)
		case "/bytes":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("mediafire.com", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://www.mediafire.com/file/abc/foto.bin", DestDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "MediaFire" || got.Filename != "foto.bin" || got.Size != uint64(len(payload)) {
		t.Fatalf("item: %+v", got)
	}
	if got.URL != "https://www.mediafire.com/file/abc/foto.bin" {
		t.Fatalf("URL da página: %s", got.URL)
	}
	if got.IdentityKey != "mediafire::https://www.mediafire.com/file/abc/foto.bin::file::" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	body, err := os.ReadFile(got.DestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != string(payload) || pages.Load() == 0 {
		t.Fatalf("arquivo %q páginas=%d", body, pages.Load())
	}
}

func TestMediaFirePastaNaoBaixa(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("mediafire.com", server.URL)
	_, err := service.Add(context.Background(), AddRequest{
		URL: "https://www.mediafire.com/folder/xyz", DestDir: t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "pasta") {
		t.Fatalf("pasta: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("a pasta foi na rede, pedidos=%d", hits.Load())
	}
}
