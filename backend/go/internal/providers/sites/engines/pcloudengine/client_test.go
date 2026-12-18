package pcloudengine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const validPublink = `{"result":0,"metadata":{"name":"Minha Pasta","isfolder":true,"contents":[{"name":"a.txt","isfolder":false,"fileid":101,"size":5},{"name":"sub","isfolder":true,"contents":[{"name":"b.bin","isfolder":false,"fileid":102,"size":7}]}]}}`

type fakePCloud struct {
	server         *httptest.Server
	mu             sync.Mutex
	pageHits       int
	apiRequests    []string
	downloadRanges []string
	downloadHits   int
}

func newFakePCloud(t *testing.T) *fakePCloud {
	t.Helper()
	fd := &fakePCloud{}
	fd.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/publink/show":
			fd.recordPage()
			serveFakePage(w, r.URL.Query().Get("code"))
		case r.URL.Path == "/getpublinkdownload":
			fd.recordAPI(r.URL.RequestURI())
			serveFakeDownloadAPI(w, r, fd.server.URL)
		case strings.HasPrefix(r.URL.Path, "/download/"):
			fd.recordDownload(r.Header.Get("Range"))
			serveFakeDownloadFile(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fd.server.Close)
	return fd
}

func useFakePCloud(t *testing.T, fd *fakePCloud) {
	t.Helper()
	oldPage, oldAPI, oldScheme := publinkPageBase, downloadAPIBase, downloadScheme
	publinkPageBase = fd.server.URL + "/publink/show"
	downloadAPIBase = fd.server.URL + "/getpublinkdownload"
	downloadScheme = "http"
	t.Cleanup(func() {
		publinkPageBase, downloadAPIBase, downloadScheme = oldPage, oldAPI, oldScheme
	})
}

func (fd *fakePCloud) recordPage() {
	fd.mu.Lock()
	defer fd.mu.Unlock()
	fd.pageHits++
}

func (fd *fakePCloud) recordAPI(uri string) {
	fd.mu.Lock()
	defer fd.mu.Unlock()
	fd.apiRequests = append(fd.apiRequests, uri)
}

func (fd *fakePCloud) recordDownload(rangeHeader string) {
	fd.mu.Lock()
	defer fd.mu.Unlock()
	fd.downloadHits++
	fd.downloadRanges = append(fd.downloadRanges, rangeHeader)
}

func (fd *fakePCloud) records() (pageHits int, apiRequests, ranges []string, downloadHits int) {
	fd.mu.Lock()
	defer fd.mu.Unlock()
	return fd.pageHits, append([]string(nil), fd.apiRequests...), append([]string(nil), fd.downloadRanges...), fd.downloadHits
}

func serveFakePage(w http.ResponseWriter, code string) {
	switch code {
	case "CODE1":
		_, _ = fmt.Fprintf(w, "<html><script>var publinkData = %s;</script></html>", validPublink)
	case "VAZIO":
		_, _ = w.Write([]byte(`<html><script>var publinkData = {"result":0,"metadata":{"name":"Vazia","isfolder":true,"contents":[]}};</script></html>`))
	case "RUIM":
		_, _ = w.Write([]byte(`<html><script>var publinkData = {"result":5,"metadata":{"name":"x","isfolder":true,"contents":[]}};</script></html>`))
	default:
		_, _ = w.Write([]byte(`<html>sem dados</html>`))
	}
}

func serveFakeDownloadAPI(w http.ResponseWriter, r *http.Request, serverURL string) {
	code := r.URL.Query().Get("code")
	fileID := r.URL.Query().Get("fileid")
	w.Header().Set("Content-Type", "application/json")
	if code != "CODE1" {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"result": 5, "hosts": []string{}, "path": ""})
		return
	}
	host := strings.TrimPrefix(serverURL, "http://")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"result": 0,
		"hosts":  []string{host},
		"path":   "/download/" + fileID,
	})
}

func serveFakeDownloadFile(w http.ResponseWriter, r *http.Request) {
	body := ""
	switch r.URL.Path {
	case "/download/101":
		body = "abcde"
	case "/download/102":
		body = "1234567"
	default:
		w.WriteHeader(http.StatusForbidden)
		return
	}
	rangeHeader := r.Header.Get("Range")
	if rangeHeader == "" {
		_, _ = w.Write([]byte(body))
		return
	}
	start := 0
	if _, err := fmt.Sscanf(rangeHeader, "bytes=%d-", &start); err != nil || start < 0 || start >= len(body) {
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(body)-1, len(body)))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write([]byte(body[start:]))
}

func TestMatchesLinksPublicosPCloud(t *testing.T) {
	cases := []struct {
		name string
		url  string
		want bool
	}{
		{name: "u.pcloud.link", url: "https://u.pcloud.link/publink/show?code=abc", want: true},
		{name: "my.pcloud.com", url: "https://my.pcloud.com/publink/show?code=abc", want: true},
		{name: "host maiúsculo", url: "https://U.PCLOUD.LINK/publink/show?code=abc", want: true},
		{name: "sem code", url: "https://u.pcloud.link/publink/show", want: false},
		{name: "path errado", url: "https://u.pcloud.link/other?code=abc", want: false},
		{name: "outro domínio", url: "https://example.com/publink/show?code=abc", want: false},
		{name: "URL inválida", url: "://inválida", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Matches(tc.url); got != tc.want {
				t.Fatalf("Matches(%q) = %v, esperava %v", tc.url, got, tc.want)
			}
		})
	}
}

func TestExtractCode(t *testing.T) {
	code, err := extractCode("https://u.pcloud.link/publink/show?code=abc%201")
	if err != nil || code != "abc 1" {
		t.Fatalf("code=%q err=%v, esperava abc 1", code, err)
	}
	if _, err := extractCode("https://u.pcloud.link/publink/show"); err == nil || !strings.Contains(err.Error(), "link do pCloud sem código de compartilhamento") {
		t.Fatalf("sem code veio %v", err)
	}
	if _, err := extractCode("://inválida?code=x"); err == nil {
		t.Fatal("URL inválida devia falhar no parse")
	}
}

func TestFlattenItemsAchataPastasEUsaFileID(t *testing.T) {
	items := []pcloudItem{
		{Name: "a.txt", FileID: 101, Size: 5},
		{Name: "sub", IsFolder: true, Contents: []pcloudItem{
			{Name: "b.bin", FileID: 102, Size: 7},
			{Name: "nested", IsFolder: true, Contents: []pcloudItem{
				{Name: "c.dat", FileID: 103, Size: 9},
			}},
		}},
	}
	got := flattenItems(items, "raiz")
	want := []ChildInfo{
		{Filename: "a.txt", Size: 5, Path: "raiz/a.txt", SourceURL: "101"},
		{Filename: "b.bin", Size: 7, Path: "raiz/sub/b.bin", SourceURL: "102"},
		{Filename: "c.dat", Size: 9, Path: "raiz/sub/nested/c.dat", SourceURL: "103"},
	}
	if len(got) != len(want) {
		t.Fatalf("veio %d itens (%+v), esperava %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %+v, esperava %+v", i, got[i], want[i])
		}
	}
	if empty := flattenItems(nil, ""); len(empty) != 0 {
		t.Fatalf("lista vazia devia continuar vazia: %+v", empty)
	}
}

func TestFileInfoLeArvoreDoPublinkEErros(t *testing.T) {
	fd := newFakePCloud(t)
	useFakePCloud(t, fd)

	name, size, children, err := FileInfo("https://u.pcloud.link/publink/show?code=CODE1")
	if err != nil {
		t.Fatal(err)
	}
	if name != "Minha Pasta" || size != 12 {
		t.Fatalf("nome/tamanho = %q/%d, esperava Minha Pasta/12", name, size)
	}
	want := []ChildInfo{
		{Filename: "a.txt", Size: 5, Path: "a.txt", SourceURL: "101"},
		{Filename: "b.bin", Size: 7, Path: "sub/b.bin", SourceURL: "102"},
	}
	if len(children) != 2 || children[0] != want[0] || children[1] != want[1] {
		t.Fatalf("filhos = %+v, esperava %+v", children, want)
	}
	pageHits, _, _, _ := fd.records()
	if pageHits != 1 {
		t.Fatalf("página buscada %d vezes, esperava 1", pageHits)
	}

	cases := []struct {
		code    string
		wantErr string
	}{
		{code: "VAZIO", wantErr: "pasta do pCloud vazia"},
		{code: "RUIM", wantErr: "pCloud recusou o link (código de erro 5)"},
		{code: "SEMDADOS", wantErr: "não foi possível ler os dados da pasta do pCloud (link inválido ou expirado)"},
	}
	for _, tc := range cases {
		_, _, _, err := FileInfo("https://u.pcloud.link/publink/show?code=" + tc.code)
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("code %s devolveu %v, esperava conter %q", tc.code, err, tc.wantErr)
		}
	}
}

func TestResolveDownloadURLUsaAPIPublica(t *testing.T) {
	fd := newFakePCloud(t)
	useFakePCloud(t, fd)
	got, err := resolveDownloadURL("CODE1", "101")
	if err != nil {
		t.Fatal(err)
	}
	if got != fd.server.URL+"/download/101" {
		t.Fatalf("URL veio %q, esperava %q", got, fd.server.URL+"/download/101")
	}
	_, api, _, _ := fd.records()
	if len(api) != 1 || !strings.Contains(api[0], "fileid=101") || !strings.Contains(api[0], "code=CODE1") {
		t.Fatalf("chamadas à API = %v", api)
	}
	if _, err := resolveDownloadURL("BAD", "101"); err == nil || !strings.Contains(err.Error(), "pCloud recusou gerar o link de download (código 5)") {
		t.Fatalf("code inválido veio %v", err)
	}
}
