package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestPartesParalelasJuntamOArquivo(t *testing.T) {
	payload := bytes.Repeat([]byte("ab"), 2<<20)
	var ranges atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("ETag", `"v1"`)
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			return
		}
		start, end := 0, len(payload)-1
		if header := r.Header.Get("Range"); header != "" {
			ranges.Add(1)
			fmt.Sscanf(header, "bytes=%d-%d", &start, &end)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[start : end+1])
			return
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	database := openEngineDB(t)
	service := New(database, 1)
	dir := t.TempDir()
	name := "grande.bin"
	parts := uint32(2)
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.URL + "/grande.bin", DestDir: dir, Filename: &name, ParallelParts: &parts,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(body) != sha256.Sum256(payload) {
		t.Fatal("arquivo juntado diferente")
	}
	if ranges.Load() < 2 {
		t.Fatalf("não pediu as duas partes, ranges=%d", ranges.Load())
	}
	if _, err := os.Stat(filepath.Join(dir, name+".part0")); !os.IsNotExist(err) {
		t.Fatal("parte 0 ficou no disco")
	}
	var left int
	if err := database.QueryRow(`SELECT COUNT(*) FROM direct_http_parts`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("partes no banco: %d %v", left, err)
	}
	sum := sha256.Sum256(payload)
	got, err := HashFile(filepath.Join(dir, name))
	if err != nil || got != hex.EncodeToString(sum[:]) {
		t.Fatalf("hash %s %v", got, err)
	}
}

func TestSemRangeBaixaEmUmFluxo(t *testing.T) {
	payload := []byte("inteiro")
	var gets, ranged atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			return
		}
		gets.Add(1)
		if r.Header.Get("Range") != "" {
			ranged.Add(1)
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	name := "um.bin"
	parts := uint32(4)
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.URL + "/um.bin", DestDir: t.TempDir(), Filename: &name, ParallelParts: &parts,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	if gets.Load() != 1 || ranged.Load() != 0 {
		t.Fatalf("gets=%d ranges=%d", gets.Load(), ranged.Load())
	}
}
