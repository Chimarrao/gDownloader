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

func TestGofileBaixaArquivoUnicoComCookie(t *testing.T) {
	payload := []byte("gofile-ok")
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": "guest-1"}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/contents/abc"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "ok",
				"data": map[string]any{
					"children": map[string]any{
						"f1": map[string]any{
							"id": "f1", "type": "file", "name": "foto.bin",
							"size": len(payload), "link": "http://" + r.Host + "/bytes",
						},
					},
				},
			})
		case r.URL.Path == "/bytes":
			downloads.Add(1)
			if r.Header.Get("Cookie") != "accountToken=guest-1" {
				http.Error(w, "sem cookie", http.StatusForbidden)
				return
			}
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("gofile.io", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://gofile.io/d/abc", DestDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "Gofile" || got.Filename != "foto.bin" {
		t.Fatalf("item: %+v", got)
	}
	if got.URL != "https://gofile.io/d/abc" {
		t.Fatalf("URL da página: %s", got.URL)
	}
	if got.IdentityKey != "gofile::https://gofile.io/d/abc::file::" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	body, err := os.ReadFile(got.DestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != string(payload) || downloads.Load() == 0 {
		t.Fatalf("arquivo %q pedidos=%d", body, downloads.Load())
	}
}

func TestGofilePastaNaoBaixaOsBytes(t *testing.T) {
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": "guest-1"}})
		case strings.HasPrefix(r.URL.Path, "/contents/pasta"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "ok",
				"data": map[string]any{
					"children": map[string]any{
						"a": map[string]any{"id": "a", "type": "file", "name": "a.bin", "size": 1, "link": "http://" + r.Host + "/bytes"},
						"b": map[string]any{"id": "b", "type": "file", "name": "b.bin", "size": 1, "link": "http://" + r.Host + "/bytes"},
					},
				},
			})
		case r.URL.Path == "/bytes":
			downloads.Add(1)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("gofile.io", server.URL)
	_, err := service.Add(context.Background(), AddRequest{
		URL: "https://gofile.io/d/pasta", DestDir: t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "pasta") {
		t.Fatalf("pasta: %v", err)
	}
	if downloads.Load() != 0 {
		t.Fatalf("a pasta pediu o arquivo, pedidos=%d", downloads.Load())
	}
}
