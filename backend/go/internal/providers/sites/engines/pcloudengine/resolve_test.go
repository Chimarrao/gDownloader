package pcloudengine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestResolveListaPastaSemPedirOLink(t *testing.T) {
	var apiHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/getpublinkdownload" {
			apiHits.Add(1)
			http.Error(w, "cedo demais", http.StatusInternalServerError)
			return
		}
		if r.URL.Path != "/publink/show" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><script>var publinkData = {"result":0,"metadata":{"name":"Album","isfolder":true,"contents":[{"name":"a.bin","isfolder":false,"fileid":101,"size":4},{"name":"extra","isfolder":true,"contents":[{"name":"b.bin","isfolder":false,"fileid":102,"size":4}]}]}};</script></html>`))
	}))
	t.Cleanup(server.Close)

	got, err := Resolve(context.Background(), "https://u.pcloud.link/publink/show?code=CODE1", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Album" || got.Code != "CODE1" || len(got.Files) != 2 {
		t.Fatalf("plano veio %+v", got)
	}
	if got.Files[1].Path != "extra/b.bin" || got.Files[1].FileID != "102" {
		t.Fatalf("subpasta veio %+v", got.Files[1])
	}
	if apiHits.Load() != 0 {
		t.Fatalf("Resolve pediu o link de download %d vezes", apiHits.Load())
	}
}

func TestDownloadURLMontaOHostDoTeste(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.TrimPrefix(server.URL, "http://")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": 0, "hosts": []string{host}, "path": "/pcloud-bytes/101",
		})
	}))
	t.Cleanup(server.Close)
	got, err := DownloadURL(context.Background(), nil, "CODE1", "101", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	want := server.URL + "/pcloud-bytes/101"
	if got != want {
		t.Fatalf("url veio %s, esperava %s", got, want)
	}
}

func TestResolveRecusaPastaVazia(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><script>var publinkData = {"result":0,"metadata":{"name":"Vazia","isfolder":true,"contents":[]}};</script></html>`))
	}))
	t.Cleanup(server.Close)
	_, err := Resolve(context.Background(), "https://my.pcloud.com/publink/show?code=VAZIO", server.URL)
	if err == nil || !strings.Contains(err.Error(), "pasta do pCloud vazia") {
		t.Fatalf("erro veio %v", err)
	}
}
