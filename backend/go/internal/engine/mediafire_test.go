package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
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

func TestMediaFireBaixaPastaComSubpasta(t *testing.T) {
	var pageA, pageB atomic.Int32
	server := mediaFireFolderServer(t, &pageA, &pageB)
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("mediafire.com", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://www.mediafire.com/folder/xyz/Album", DestDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "MediaFire" || !got.IsFolder || got.Filename != "Album" {
		t.Fatalf("item: %+v", got)
	}
	if got.IdentityKey != "mediafire::https://www.mediafire.com/folder/xyz/Album::folder::" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	if pageA.Load() != 1 || pageB.Load() != 1 {
		t.Fatalf("páginas a=%d b=%d", pageA.Load(), pageB.Load())
	}
	if _, err := os.ReadFile(got.DestPath + "/a.bin"); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(got.DestPath + "/extra/b.bin")
	if err != nil || string(body) != "bbbb" {
		t.Fatalf("subpasta: %q %v", body, err)
	}
}

func TestMediaFirePastaBaixaSoOMarcadoERetomaOPronto(t *testing.T) {
	var pageA, pageB atomic.Int32
	server := mediaFireFolderServer(t, &pageA, &pageB)
	defer server.Close()

	dest := t.TempDir()
	if err := os.MkdirAll(dest+"/Album/extra", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest+"/Album/extra/b.bin", []byte("bbbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	pageAURL := "https://www.mediafire.com/file/a/a.bin"
	pageBURL := "https://www.mediafire.com/file/b/b.bin"
	service := New(openEngineDB(t), 1)
	service.setAPIBase("mediafire.com", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://www.mediafire.com/folder/xyz/Album", DestDir: dest,
		SelectedChildren: []string{pageBURL, pageAURL},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	wantID := "mediafire::https://www.mediafire.com/folder/xyz/Album::folder::" + pageAURL + "|" + pageBURL
	if got.IdentityKey != wantID {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	if pageA.Load() != 1 || pageB.Load() != 0 {
		t.Fatalf("páginas a=%d b=%d", pageA.Load(), pageB.Load())
	}
	if _, err := os.Stat(dest + "/Album/a.bin"); err != nil {
		t.Fatal(err)
	}
}

func TestMediaFireSelecaoSemArquivoRecusa(t *testing.T) {
	var pageA, pageB atomic.Int32
	server := mediaFireFolderServer(t, &pageA, &pageB)
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("mediafire.com", server.URL)
	_, err := service.Add(context.Background(), AddRequest{
		URL: "https://www.mediafire.com/folder/xyz/Album", DestDir: t.TempDir(),
		SelectedChildren: []string{"https://www.mediafire.com/file/nao/existe.bin"},
	})
	if err == nil || err.Error() != "Pasta do MediaFire vazia ou sem arquivos acessíveis" {
		t.Fatalf("seleção: %v", err)
	}
}

func TestMediaFireFragmentoBaixaSoASubpasta(t *testing.T) {
	var pageA, pageB atomic.Int32
	server := mediaFireFolderServer(t, &pageA, &pageB)
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("mediafire.com", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://www.mediafire.com/folder/xyz/Album#sub", DestDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if pageA.Load() != 0 || pageB.Load() != 1 {
		t.Fatalf("páginas a=%d b=%d", pageA.Load(), pageB.Load())
	}
	if _, err := os.Stat(got.DestPath + "/a.bin"); !os.IsNotExist(err) {
		t.Fatalf("a raiz entrou na subpasta: %v", err)
	}
	body, err := os.ReadFile(got.DestPath + "/b.bin")
	if err != nil || string(body) != "bbbb" {
		t.Fatalf("subpasta: %q %v", body, err)
	}
}

func TestCaminhoDoFilhoRecusaSaidaDaPasta(t *testing.T) {
	if _, err := childDiskPath("/tmp/album", plannedFile{name: "x", relPath: "../x"}); err == nil {
		t.Fatal("aceitou ..")
	}
	if _, err := childDiskPath("/tmp/album", plannedFile{name: "a.bin"}); err != nil {
		t.Fatal(err)
	}
}

func mediaFireFolderServer(t *testing.T, pageA, pageB *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/api/1.4/folder/get_info.php":
			fmt.Fprint(w, `{"response":{"folder_info":{"name":"Album"}}}`)
		case r.URL.Path == "/api/1.4/folder/get_content.php" && q.Get("folder_key") == "xyz" && q.Get("content_type") == "files":
			fmt.Fprint(w, `{"response":{"folder_content":{"files":[{"filename":"a.bin","size":"4","mimetype":"text/plain","links":{"normal_download":"https://www.mediafire.com/file/a/a.bin"}}],"more_chunks":"no"}}}`)
		case r.URL.Path == "/api/1.4/folder/get_content.php" && q.Get("folder_key") == "xyz" && q.Get("content_type") == "folders":
			fmt.Fprint(w, `{"response":{"folder_content":{"folders":[{"folderkey":"sub","name":"extra"}],"more_chunks":"no"}}}`)
		case r.URL.Path == "/api/1.4/folder/get_content.php" && q.Get("folder_key") == "sub" && q.Get("content_type") == "files":
			fmt.Fprint(w, `{"response":{"folder_content":{"files":[{"filename":"b.bin","size":"4","links":{"normal_download":"https://www.mediafire.com/file/b/b.bin"}}],"more_chunks":"no"}}}`)
		case r.URL.Path == "/api/1.4/folder/get_content.php" && q.Get("folder_key") == "sub":
			fmt.Fprint(w, `{"response":{"folder_content":{"folders":[],"more_chunks":"no"}}}`)
		case r.URL.Path == "/file/a/a.bin":
			pageA.Add(1)
			fmt.Fprintf(w, `<a id="downloadButton" href="http://%s/bytes/a">baixar</a>`, r.Host)
		case r.URL.Path == "/file/b/b.bin":
			pageB.Add(1)
			fmt.Fprintf(w, `<a id="downloadButton" href="http://%s/bytes/b">baixar</a>`, r.Host)
		case r.URL.Path == "/bytes/a":
			_, _ = w.Write([]byte("aaaa"))
		case r.URL.Path == "/bytes/b":
			_, _ = w.Write([]byte("bbbb"))
		default:
			http.NotFound(w, r)
		}
	}))
}
