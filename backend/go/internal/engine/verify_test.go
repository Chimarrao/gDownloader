package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHashCertoConcluiEHashErradoCorrompe(t *testing.T) {
	payload := []byte("arquivo-ok")
	sum := sha256.Sum256(payload)
	good := hex.EncodeToString(sum[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	name := "ok.bin"
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.URL + "/ok.bin#sha256=" + good, DestDir: t.TempDir(), Filename: &name,
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.ExpectedHash == nil || item.ExpectedHash.Value != good {
		t.Fatalf("hash não saiu da URL: %+v", item.ExpectedHash)
	}
	waitStatus(t, service, item.ID, "complete")

	badName := "ruim.bin"
	bad, err := service.Add(context.Background(), AddRequest{
		URL:     server.URL + "/ruim.bin#sha256=0000000000000000000000000000000000000000000000000000000000000000",
		DestDir: t.TempDir(), Filename: &badName,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, bad.ID, "corrupted")
	got := mustItem(t, service, bad.ID)
	if got.Error == nil || got.ErrorKind == nil || *got.ErrorKind != "integrity" {
		t.Fatalf("corrupção: %+v", got)
	}
}

func TestHtmlDisfarcadoNaoConclui(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><body>erro</body></html>"))
	}))
	defer server.Close()
	service := New(openEngineDB(t), 1)
	name := "foto.bin"
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.URL + "/foto.bin", DestDir: t.TempDir(), Filename: &name,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "corrupted")
}
