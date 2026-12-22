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

func TestGofileBaixaPastaInteira(t *testing.T) {
	var a, b atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": "guest-1"}})
		case strings.HasPrefix(r.URL.Path, "/contents/pasta"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "ok",
				"data": map[string]any{
					"name": "Album",
					"children": map[string]any{
						"a": map[string]any{"id": "a", "type": "file", "name": "a.bin", "size": 4, "link": "http://" + r.Host + "/a"},
						"b": map[string]any{"id": "b", "type": "file", "name": "b.bin", "size": 4, "link": "http://" + r.Host + "/b"},
					},
				},
			})
		case r.URL.Path == "/a":
			a.Add(1)
			if r.Header.Get("Cookie") != "accountToken=guest-1" {
				http.Error(w, "sem cookie", http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("aaaa"))
		case r.URL.Path == "/b":
			b.Add(1)
			_, _ = w.Write([]byte("bbbb"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("gofile.io", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://gofile.io/d/pasta", DestDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.IdentityKey != "gofile::https://gofile.io/d/pasta::folder::" || !got.IsFolder || got.Filename != "Album" {
		t.Fatalf("item: %+v", got)
	}
	if a.Load() != 1 || b.Load() != 1 {
		t.Fatalf("pedidos a=%d b=%d", a.Load(), b.Load())
	}
	body, err := os.ReadFile(got.DestPath + "/a.bin")
	if err != nil || string(body) != "aaaa" {
		t.Fatalf("a.bin: %q %v", body, err)
	}
}

func TestGofilePastaBaixaSoOMarcadoERetomaOPronto(t *testing.T) {
	var a, b atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": "guest-1"}})
		case strings.HasPrefix(r.URL.Path, "/contents/pasta"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "ok",
				"data": map[string]any{
					"name": "Album",
					"children": map[string]any{
						"a": map[string]any{"id": "a", "type": "file", "name": "a.bin", "size": 4, "link": "http://" + r.Host + "/a"},
						"b": map[string]any{"id": "b", "type": "file", "name": "b.bin", "size": 4, "link": "http://" + r.Host + "/b"},
					},
				},
			})
		case r.URL.Path == "/a":
			a.Add(1)
			_, _ = w.Write([]byte("aaaa"))
		case r.URL.Path == "/b":
			b.Add(1)
			_, _ = w.Write([]byte("bbbb"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dest := t.TempDir()
	if err := os.MkdirAll(dest+"/Album", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest+"/Album/b.bin", []byte("bbbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	pageA := "https://gofile.io/d/pasta?file=a"
	pageB := "https://gofile.io/d/pasta?file=b"
	service := New(openEngineDB(t), 1)
	service.setAPIBase("gofile.io", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://gofile.io/d/pasta", DestDir: dest,
		SelectedChildren: []string{pageB, pageA},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	wantID := "gofile::https://gofile.io/d/pasta::folder::" + pageA + "|" + pageB
	if got.IdentityKey != wantID {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	if a.Load() != 1 || b.Load() != 0 {
		t.Fatalf("pedidos a=%d b=%d", a.Load(), b.Load())
	}
}

func TestGofileSelecaoSemArquivoRecusa(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/accounts" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": "guest-1"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok",
			"data": map[string]any{
				"name": "Album",
				"children": map[string]any{
					"a": map[string]any{"id": "a", "type": "file", "name": "a.bin", "size": 1, "link": "http://" + r.Host + "/a"},
				},
			},
		})
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("gofile.io", server.URL)
	_, err := service.Add(context.Background(), AddRequest{
		URL: "https://gofile.io/d/pasta", DestDir: t.TempDir(),
		SelectedChildren: []string{"https://gofile.io/d/pasta?file=nao-existe"},
	})
	if err == nil || err.Error() != "Gofile: nenhum arquivo selecionado disponível" {
		t.Fatalf("seleção: %v", err)
	}
}
