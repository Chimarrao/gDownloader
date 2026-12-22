package sites

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMediaFireExtraiChaveNomeELink(t *testing.T) {
	p := MediaFireProvider{}
	key := p.ExtractFolderKey("https://www.mediafire.com/folder/abc123/nome#sub")
	if key == nil || *key != "abc123" {
		t.Fatalf("chave: %v", key)
	}
	sub := p.ExtractSelectedSubfolderKey("https://www.mediafire.com/folder/abc123/nome#sub")
	if sub == nil || *sub != "sub" {
		t.Fatalf("subpasta: %v", sub)
	}
	name := p.ExtractFilenameFromURL("https://www.mediafire.com/file/zzzz/filme.mkv/file")
	if name == nil || *name != "filme.mkv" {
		t.Fatalf("nome: %v", name)
	}
	link := p.ExtractDirectLink(`<a id="downloadButton" href="https://download.mediafire.com/get/x">baixar</a>`)
	if link == nil || *link != "https://download.mediafire.com/get/x" {
		t.Fatalf("link: %v", link)
	}
	swapped := p.ExtractDirectLink(`<a href="https://download.mediafire.com/get/y" id="downloadButton">baixar</a>`)
	if swapped == nil || *swapped != "https://download.mediafire.com/get/y" {
		t.Fatalf("href antes do id: %v", swapped)
	}
}

func TestMediaFireTamanhoVemComoTexto(t *testing.T) {
	if got := mediafireFileSize(map[string]interface{}{"size": "42"}); got != 42 {
		t.Fatalf("tamanho: %d", got)
	}
	if got := mediafireFileSize(map[string]interface{}{"size": 42}); got != 0 {
		t.Fatalf("número solto não é o formato da API: %d", got)
	}
}

func TestMediaFireListaPastaNoServidorLocal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/api/1.4/folder/get_info.php":
			fmt.Fprintf(w, `{"response":{"folder_info":{"name":"Album:1"}}}`)
		case q.Get("content_type") == "files" && q.Get("folder_key") == "raiz":
			fmt.Fprint(w, `{"response":{"folder_content":{"files":[{"filename":"a/b.bin","size":"4","links":{"normal_download":"https://www.mediafire.com/file/a/a.bin"}}],"more_chunks":"no"}}}`)
		case q.Get("content_type") == "folders" && q.Get("folder_key") == "raiz":
			fmt.Fprint(w, `{"response":{"folder_content":{"folders":[{"folderkey":"sub","name":"extra"}],"more_chunks":"no"}}}`)
		case q.Get("content_type") == "files" && q.Get("folder_key") == "sub":
			fmt.Fprint(w, `{"response":{"folder_content":{"files":[{"filename":"b.bin","size":"2","mimetype":"text/plain","links":{"normal_download":"https://www.mediafire.com/file/b/b.bin"}}],"more_chunks":"no"}}}`)
		default:
			fmt.Fprint(w, `{"response":{"folder_content":{"folders":[],"more_chunks":"no"}}}`)
		}
	}))
	defer server.Close()

	p := MediaFireProvider{}
	info, err := p.FileInfo(context.Background(), server.Client(), "https://www.mediafire.com/folder/raiz/nome#sub", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if info.Filename != "Album_1" || !info.IsFolder || info.Children == nil || len(*info.Children) != 1 {
		t.Fatalf("info: %+v", info)
	}
	child := (*info.Children)[0]
	if child.Path == nil || *child.Path != "b.bin" || child.SourceURL == nil {
		t.Fatalf("filho: %+v", child)
	}
	root, err := p.ListFolder(context.Background(), server.Client(), "https://www.mediafire.com/folder/raiz/nome#ausente", server.URL)
	if err != nil || len(root.Files) != 2 || root.Files[1].Path != "extra/b.bin" {
		t.Fatalf("raiz: %+v %v", root, err)
	}
}
