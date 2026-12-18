package onedriveengine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

const testRoot = "/personal/user/Documents/Minha Pasta"

type fakeDrive struct {
	server         *httptest.Server
	mu             sync.Mutex
	apiRequests    []string
	downloadRanges []string
	shareHits      int
	downloadHits   int
}

func newFakeDrive(t *testing.T) *fakeDrive {
	t.Helper()
	fd := &fakeDrive{}
	contents := map[string]string{
		testRoot + "/a.txt":     "abcde",
		testRoot + "/sub/b.bin": "1234567",
	}
	fd.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasPrefix(path, "/:f:/") {
			fd.recordShare()
			http.SetCookie(w, &http.Cookie{Name: "FedAuth", Value: "anon", Path: "/"})
			target := fd.server.URL + "/personal/user/_layouts/15/onedrive.aspx?id=" + url.QueryEscape(testRoot)
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if c, err := r.Cookie("FedAuth"); err != nil || c.Value != "anon" {
			http.Error(w, "sem cookie anônimo", http.StatusUnauthorized)
			return
		}
		if path == "/personal/user/_layouts/15/download.aspx" {
			fd.recordDownload(r.Header.Get("Range"))
			serveFakeDownload(w, r, contents)
			return
		}
		if strings.Contains(path, "GetFolderByServerRelativeUrl('") {
			fd.recordAPI(r.RequestURI)
			if !strings.Contains(r.Header.Get("Accept"), "application/json;odata=verbose") {
				http.Error(w, "sem Accept OData", http.StatusBadRequest)
				return
			}
			serveFakeList(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(fd.server.Close)
	return fd
}

func (fd *fakeDrive) shareURL() string {
	return fd.server.URL + "/:f:/g/personal/user/token"
}

func (fd *fakeDrive) recordShare() {
	fd.mu.Lock()
	defer fd.mu.Unlock()
	fd.shareHits++
}

func (fd *fakeDrive) recordAPI(uri string) {
	fd.mu.Lock()
	defer fd.mu.Unlock()
	fd.apiRequests = append(fd.apiRequests, uri)
}

func (fd *fakeDrive) recordDownload(rangeHeader string) {
	fd.mu.Lock()
	defer fd.mu.Unlock()
	fd.downloadHits++
	fd.downloadRanges = append(fd.downloadRanges, rangeHeader)
}

func (fd *fakeDrive) records() (apiRequests, downloadRanges []string, shareHits, downloadHits int) {
	fd.mu.Lock()
	defer fd.mu.Unlock()
	return append([]string(nil), fd.apiRequests...), append([]string(nil), fd.downloadRanges...), fd.shareHits, fd.downloadHits
}

func serveFakeList(w http.ResponseWriter, r *http.Request) {
	marker := "GetFolderByServerRelativeUrl('"
	i := strings.Index(r.URL.Path, marker)
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	rest := r.URL.Path[i+len(marker):]
	j := strings.Index(rest, "')/")
	if j < 0 {
		http.NotFound(w, r)
		return
	}
	folder := rest[:j]
	kind := rest[j+len("')/"):]

	type item struct {
		Name              string `json:"Name"`
		ServerRelativeUrl string `json:"ServerRelativeUrl"`
		Length            string `json:"Length"`
	}
	results := []item{}
	switch {
	case folder == testRoot && kind == "Files":
		results = append(results, item{Name: "a.txt", ServerRelativeUrl: testRoot + "/a.txt", Length: "5"})
	case folder == testRoot && kind == "Folders":
		results = append(results,
			item{Name: "Forms", ServerRelativeUrl: testRoot + "/Forms"},
			item{Name: "sub", ServerRelativeUrl: testRoot + "/sub"},
		)
	case folder == testRoot+"/sub" && kind == "Files":
		results = append(results, item{Name: "b.bin", ServerRelativeUrl: testRoot + "/sub/b.bin", Length: "7"})
	case folder == testRoot+"/sub" && kind == "Folders":
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json;odata=verbose")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"d": map[string]interface{}{"results": results}})
}

func serveFakeDownload(w http.ResponseWriter, r *http.Request, contents map[string]string) {
	body, ok := contents[r.URL.Query().Get("SourceUrl")]
	if !ok {
		http.NotFound(w, r)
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

func TestMatchesSomenteLinkDeCompartilhamentoSharePoint(t *testing.T) {
	cases := []struct {
		name string
		url  string
		want bool
	}{
		{name: "link :f: válido", url: "https://contoso-my.sharepoint.com/:f:/g/personal/user/abc", want: true},
		{name: "host maiúsculo", url: "https://CONTOSO-MY.SHAREPOINT.COM/:f:/g/personal/user/abc", want: true},
		{name: "URL de navegação crua", url: "https://contoso-my.sharepoint.com/personal/user/_layouts/15/onedrive.aspx?id=x", want: false},
		{name: "outro domínio", url: "https://example.com/:f:/g/personal/user/abc", want: false},
		{name: "outro tipo de link", url: "https://contoso-my.sharepoint.com/:b:/g/personal/user/abc", want: false},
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

func TestParseSPLength(t *testing.T) {
	cases := []struct {
		in   string
		want uint64
	}{
		{in: "0", want: 0},
		{in: "5", want: 5},
		{in: "18446744073709551615", want: 18446744073709551615},
		{in: "", want: 0},
		{in: "abc", want: 0},
		{in: "-1", want: 0},
	}
	for _, tc := range cases {
		if got := parseSPLength(tc.in); got != tc.want {
			t.Errorf("parseSPLength(%q) = %d, esperava %d", tc.in, got, tc.want)
		}
	}
}

func TestFileInfoListaArvoreComCookieEEncodingDePath(t *testing.T) {
	drive := newFakeDrive(t)
	name, size, children, err := FileInfo(drive.shareURL())
	if err != nil {
		t.Fatal(err)
	}
	if name != "Minha Pasta" || size != 12 {
		t.Fatalf("nome/tamanho = %q/%d, esperava Minha Pasta/12", name, size)
	}
	if len(children) != 2 {
		t.Fatalf("veio %d filhos (%+v), esperava 2 (Forms deve ser pulada)", len(children), children)
	}
	want := []ChildInfo{
		{Filename: "a.txt", Size: 5, IsFolder: false, Path: "a.txt", SourceURL: testRoot + "/a.txt"},
		{Filename: "b.bin", Size: 7, IsFolder: false, Path: "sub/b.bin", SourceURL: testRoot + "/sub/b.bin"},
	}
	for i := range want {
		if children[i] != want[i] {
			t.Errorf("filho %d = %+v, esperava %+v", i, children[i], want[i])
		}
	}
	api, _, shareHits, _ := drive.records()
	if shareHits != 1 {
		t.Fatalf("bootstrap visitou o link %d vezes, esperava 1", shareHits)
	}
	if len(api) != 4 {
		t.Fatalf("esperava 4 chamadas à API (raiz+sub, Files+Folders), veio %d: %v", len(api), api)
	}
	for _, uri := range api {
		if !strings.Contains(uri, "%20Pasta") || strings.Contains(uri, "+Pasta") {
			t.Fatalf("URL da API não usou %%20 no espaço do path: %s", uri)
		}
	}
}

func TestFileInfoSemIDDevolveErro(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("login"))
	}))
	defer server.Close()
	_, _, _, err := FileInfo(server.URL + "/:f:/g/personal/user/token")
	if err == nil || !strings.Contains(err.Error(), "não foi possível identificar a pasta compartilhada") {
		t.Fatalf("erro veio %v, esperava falha de pasta compartilhada não identificada", err)
	}
}
