package sites

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestGofileReconheceOCodigoComoORust(t *testing.T) {
	p := GofileProvider{}
	if !p.Matches("https://gofile.io/d/XkVXyk") || !p.Matches("https://www.gofile.io/d/AbCdef") {
		t.Fatal("host do Gofile deveria casar")
	}
	if p.Matches("https://pixeldrain.com/u/abc") || p.Matches("https://gofile.io.evil.com/d/abc") {
		t.Fatal("host parecido não é Gofile")
	}
	if p.ContentID("https://gofile.io/d/XkVXyk") != "XkVXyk" {
		t.Fatalf("código: %s", p.ContentID("https://gofile.io/d/XkVXyk"))
	}
	if p.ContentID("https://gofile.io/") != "" {
		t.Fatal("a raiz não tem código")
	}
	if !p.Matches("https://gofile.io/") {
		t.Fatal("a raiz ainda é Gofile no /detect")
	}
}

func TestGofileWebsiteTokenEHexDe64(t *testing.T) {
	p := GofileProvider{}
	a := p.websiteToken("tok123")
	b := p.websiteToken("tok123")
	if a != b || len(a) != 64 {
		t.Fatalf("token %q e %q", a, b)
	}
	for _, c := range a {
		if !strings.ContainsRune("0123456789abcdef", c) {
			t.Fatalf("não é hex: %q", a)
		}
	}
}

func TestGofileFileInfoArquivoEPasta(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": "guest"}})
		case strings.HasPrefix(r.URL.Path, "/contents/um"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "ok",
				"data": map[string]any{
					"type": "file", "id": "um", "name": "a/b.bin", "size": 4,
					"mimetype": "text/plain", "link": "http://cdn/a",
				},
			})
		case strings.HasPrefix(r.URL.Path, "/contents/pasta"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "ok",
				"data": map[string]any{
					"name": "Meu:Album",
					"children": map[string]any{
						"sub": map[string]any{"type": "folder", "id": "sub", "name": "dentro"},
						"b":   map[string]any{"type": "file", "id": "b", "name": "b.bin", "size": 2, "link": "http://cdn/b"},
						"a":   map[string]any{"type": "file", "id": "a", "name": "a.bin", "size": 1, "mimetype": "text/plain", "link": "http://cdn/a"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	p := GofileProvider{}
	info, err := p.FileInfo(context.Background(), server.Client(), "https://gofile.io/d/um", server.URL)
	if err != nil || info.Filename != "a/b.bin" || info.Size != 4 || info.IsFolder || info.MimeType == nil || *info.MimeType != "text/plain" {
		t.Fatalf("arquivo: %+v %v", info, err)
	}
	folder, err := p.FileInfo(context.Background(), server.Client(), "https://www.gofile.io/d/pasta", server.URL)
	if err != nil || !folder.IsFolder || folder.Filename != "Meu_Album" || folder.Size != 3 || folder.Children == nil || len(*folder.Children) != 2 {
		t.Fatalf("pasta: %+v %v", folder, err)
	}
	kids := *folder.Children
	if kids[0].Filename != "a.bin" || kids[0].SourceURL == nil || *kids[0].SourceURL != "https://gofile.io/d/pasta?file=a" {
		t.Fatalf("filho: %+v", kids[0])
	}
	_, err = p.FileInfo(context.Background(), server.Client(), "https://gofile.io/login", server.URL)
	if err == nil || err.Error() != "URL do Gofile inválida: https://gofile.io/login" {
		t.Fatalf("url: %v", err)
	}
}

func TestGofileResolveSanitizaEIgnoraSubpasta(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/accounts" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": "guest"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok",
			"data": map[string]any{
				"name": "",
				"children": map[string]any{
					"a": map[string]any{"type": "file", "id": "a", "name": "a/b.bin", "size": 3, "link": "http://cdn/a"},
				},
			},
		})
	}))
	defer server.Close()

	got, err := (GofileProvider{}).Resolve(context.Background(), server.Client(), "https://gofile.io/d/x", server.URL)
	if err != nil || got.Folder || got.Title != "a_b.bin" || got.Token != "guest" || len(got.Files) != 1 {
		t.Fatalf("resolve: %+v %v", got, err)
	}
	if got.Files[0].FetchURL != "http://cdn/a" || got.Files[0].PageURL != "https://gofile.io/d/x?file=a" {
		t.Fatalf("arquivo: %+v", got.Files[0])
	}
	if gofileCachedToken != "" {
		t.Fatal("servidor de teste gravou o cache global")
	}
}

func TestGofileSessaoRecusadaCriaOutra(t *testing.T) {
	var posts atomic.Int32
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/accounts" {
			n := posts.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": "t" + string(rune('0'+n))}})
			return
		}
		n := reads.Add(1)
		if n == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "error-notPremium"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer t2" {
			t.Errorf("segunda sessão: %s", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok",
			"data":   map[string]any{"type": "file", "id": "z", "name": "z.bin", "size": 1, "link": "http://cdn/z"},
		})
	}))
	defer server.Close()

	got, err := (GofileProvider{}).Resolve(context.Background(), server.Client(), "https://gofile.io/d/z", server.URL)
	if err != nil || got.Token != "t2" || posts.Load() != 2 {
		t.Fatalf("retry: %+v %v posts=%d", got, err, posts.Load())
	}
}

func TestGofileRateLimitEListaVazia(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/accounts" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": "t"}})
			return
		}
		if strings.Contains(r.URL.Path, "/contents/limite") {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "error-rateLimit"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "data": map[string]any{"children": map[string]any{}}})
	}))
	defer server.Close()

	p := GofileProvider{}
	_, err := p.Resolve(context.Background(), server.Client(), "https://gofile.io/d/limite", server.URL)
	if err == nil || err.Error() != "RATE_LIMIT:120:Gofile limitou as requisições. Retry automático agendado." {
		t.Fatalf("limite: %v", err)
	}
	_, err = p.Resolve(context.Background(), server.Client(), "https://gofile.io/d/vazio", server.URL)
	if err == nil || err.Error() != "Gofile: nenhum arquivo encontrado neste link" {
		t.Fatalf("vazio: %v", err)
	}
}
