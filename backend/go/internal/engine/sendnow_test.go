package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gdownloader-go/internal/providers/sites"
)

// sendNowFake junta o helper do Electron (sendnow_resolve), o site (pasta, título e o POST
// download2) e o servidor de arquivos (exige o Referer do site e traz o nome no Content-Disposition).
type sendNowFake struct {
	*httptest.Server
	mode     string // "", "manual", "post"
	lastBody atomic.Value
	contents map[string][]byte
}

func newSendNowFake(t *testing.T, mode string) *sendNowFake {
	t.Helper()
	fake := &sendNowFake{mode: mode, contents: map[string][]byte{"abc123def": teraboxContent(20_000, 12), "xyz789ghi": teraboxContent(9_000, 13)}}
	fake.Server = httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(fake.Close)
	port := url.URL{Host: strings.TrimPrefix(fake.URL, "http://")}
	t.Setenv("SENDNOW_PROXY_PORT", port.Port())
	t.Setenv("GDOWNLOADER_HELPER_TOKEN", "token-sendnow")
	return fake
}

func (f *sendNowFake) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/" && r.Header.Get("X-GDownloader-Token") != "":
		f.helper(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/":
		_ = r.ParseForm()
		http.Redirect(w, r, f.URL+"/dl/"+r.PostForm.Get("id"), http.StatusFound)
	case strings.HasPrefix(r.URL.Path, "/s/FOLD1"):
		fmt.Fprint(w, `<table><tr class="selectable"><td><a href="https://send.now/abc123def"> um.bin </a></td><td><span>19.5 KB</span></td></tr>
			<tr class="selectable"><td><a href="https://send.now/xyz789ghi">dois.bin</a></td><td><span>8.8 KB</span></td></tr></table>`)
	case strings.HasPrefix(r.URL.Path, "/dl/"):
		id := strings.TrimPrefix(r.URL.Path, "/dl/")
		if r.Header.Get("Referer") != "https://send.now/" || f.contents[id] == nil {
			http.Error(w, "negado", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(url.PathEscape("arquivo "+id+".bin"), "%20", " ")+`"`)
		http.ServeContent(w, r, id, time.Time{}, bytes.NewReader(f.contents[id]))
	case f.contents[strings.Trim(r.URL.Path, "/")] != nil:
		fmt.Fprintf(w, "<html><title>%s.bin - Send.now</title></html>", strings.Trim(r.URL.Path, "/"))
	default:
		http.NotFound(w, r)
	}
}

func (f *sendNowFake) helper(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.lastBody.Store(body)
	id := strings.TrimPrefix(fmt.Sprint(body["url"]), "https://send.now/")
	switch f.mode {
	case "manual":
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Error: SENDNOW_MANUAL_VERIFICATION_REQUIRED"})
	case "post":
		_ = json.NewEncoder(w).Encode(map[string]string{"rand": "r1", "downloadId": id, "referer": "https://send.now/" + id})
	default:
		_ = json.NewEncoder(w).Encode(map[string]string{"url": f.URL + "/dl/" + id})
	}
}

func addSendNow(t *testing.T, mode, link string, selected []string) (*Service, Item, error) {
	t.Helper()
	fake := newSendNowFake(t, mode)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("send.now", fake.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: link, DestDir: t.TempDir(), SelectedChildren: selected})
	return service, item, err
}

// Arquivo: nome e tamanho vêm do primeiro byte do link temporário (Content-Disposition e Content-Range).
func TestSendNowArquivoLeNomeETamanhoDoLinkTemporario(t *testing.T) {
	service, item, err := addSendNow(t, "", "https://send.now/abc123def", nil)
	if err != nil {
		t.Fatal(err)
	}
	if item.Provider != "Send.now" || item.Filename != "arquivo abc123def.bin" || item.Size != 20_000 || !strings.HasPrefix(item.IdentityKey, "sendnow::") {
		t.Fatalf("item: provider=%s nome=%q tamanho=%d identidade=%s", item.Provider, item.Filename, item.Size, item.IdentityKey)
	}
	waitStatus(t, service, item.ID, "complete")
	if data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath); err != nil || len(data) != 20_000 {
		t.Fatalf("arquivo: erro=%v tamanho=%d", err, len(data))
	}
}

func TestSendNowPastaBaixaSoOMarcado(t *testing.T) {
	marked := []string{"https://send.now/xyz789ghi"}
	service, item, err := addSendNow(t, "", "https://send.now/s/FOLD1/Minha_Pasta", marked)
	if err != nil {
		t.Fatal(err)
	}
	if !item.IsFolder || item.Filename != "Minha_Pasta" || len(item.Children) != 1 {
		t.Fatalf("pasta: %v %s filhos=%d", item.IsFolder, item.Filename, len(item.Children))
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if data, err := os.ReadFile(filepath.Join(got.DestPath, "dois.bin")); err != nil || len(data) != 9_000 {
		t.Fatalf("dois.bin: erro=%v tamanho=%d", err, len(data))
	}
	if _, err := os.Stat(filepath.Join(got.DestPath, "um.bin")); !os.IsNotExist(err) {
		t.Fatalf("um.bin não foi marcado: %v", err)
	}
}

func TestSendNowSelecaoQueNaoCasaFalha(t *testing.T) {
	_, _, err := addSendNow(t, "", "https://send.now/s/FOLD1/Minha_Pasta", []string{"https://send.now/nada"})
	if err == nil || !strings.Contains(err.Error(), "Send.now: nenhum arquivo selecionado disponível") {
		t.Fatalf("erro = %v", err)
	}
}

// Sem o link no helper, o POST op=download2 com os dados que ele deu devolve o endereço (Location).
func TestSendNowPlanoBPeloPOST(t *testing.T) {
	service, item, err := addSendNow(t, "post", "https://send.now/abc123def", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
}

// O Cloudflare pede confirmação humana: o link entra na fila (o nome vem da página), e na hora de
// baixar o item espera com a página do host para o usuário abrir, sem tentar de novo sozinho.
func TestSendNowVerificacaoManualEsperaComAPagina(t *testing.T) {
	service, item, err := addSendNow(t, "manual", "https://send.now/abc123def", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "waiting_captcha")
	got := mustItem(t, service, item.ID)
	if got.CaptchaType == nil || *got.CaptchaType != "manual" || got.CaptchaPageURL == nil || *got.CaptchaPageURL != "https://send.now/abc123def" {
		t.Fatalf("captcha: tipo=%v página=%v", got.CaptchaType, got.CaptchaPageURL)
	}
	if got.Error == nil || !strings.Contains(*got.Error, "confirmação na página do host") {
		t.Fatalf("mensagem: %v", got.Error)
	}
}

// Com o Tor ligado para o download, o helper navega pelo mesmo circuito que vai baixar (o host
// amarra o link temporário ao IP de saída): o motor repassa o SOCKS isolado da rota.
func TestSendNowRepassaOProxyDaRotaAoHelper(t *testing.T) {
	fake := newSendNowFake(t, "")
	service := New(openEngineDB(t), 1)
	service.setAPIBase("send.now", fake.URL)
	user, pass := "gdl-abcd1234-0", "segredo"
	service.seed(Item{ID: "tor-1", Provider: "Send.now", Status: "downloading", NetworkRoute: &NetworkRoute{
		Mode: "tor", ProxyHost: "127.0.0.1", ProxyPort: 9050, ProxyUsername: &user, ProxyPassword: &pass,
	}})
	proxy := service.proxyURLFor("tor-1")
	if proxy != "socks5://gdl-abcd1234-0:segredo@127.0.0.1:9050" {
		t.Fatalf("proxy = %q", proxy)
	}
	if _, err := (sites.SendNowProvider{}).Resolve(sites.WithProxyURL(context.Background(), proxy), nil, "abc123def", fake.URL); err != nil {
		t.Fatal(err)
	}
	if body, _ := fake.lastBody.Load().(map[string]any); body["proxy"] != proxy {
		t.Fatalf("o helper recebeu %v", body)
	}
	service.seed(Item{ID: "direto", Provider: "Send.now", Status: "downloading"})
	if got := service.proxyURLFor("direto"); got != "" {
		t.Fatalf("download direto não tem proxy: %q", got)
	}
}
