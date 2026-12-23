package engine

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// rapidgatorFake imita o fluxo gratuito do Rapidgator: página com as variáveis do site, o AJAX do
// temporizador, o AJAX do link, a página de captcha e o arquivo (que exige o cookie da sessão).
type rapidgatorFake struct {
	*httptest.Server
	mode    string
	content []byte
}

func newRapidgatorFake(t *testing.T, mode string) *rapidgatorFake {
	t.Helper()
	fake := &rapidgatorFake{mode: mode, content: teraboxContent(40*1024, 9)}
	fake.Server = httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(fake.Close)
	return fake
}

func (f *rapidgatorFake) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/file/0a1b2c3d") {
		f.page(w)
		return
	}
	switch r.URL.Path {
	case "/download/AjaxStartTimer":
		_, _ = fmt.Fprint(w, `{"state":"started","sid":"sid-1","secs":0}`)
	case "/download/AjaxGetDownloadLink":
		if f.mode == "captcha" {
			_, _ = fmt.Fprint(w, `{"state":"error","code":"error_captcha"}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"state":"done","download_link":"%s/dl/arq.bin"}`, f.URL)
	case "/download/captcha":
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			if r.PostForm.Get("g-recaptcha-response") != "tok-ok" {
				fmt.Fprint(w, `<div class="g-recaptcha" data-sitekey="RGKEY"></div>`)
				return
			}
			http.Redirect(w, r, "/dl/arq.bin", http.StatusFound)
			return
		}
		fmt.Fprint(w, `<div class="g-recaptcha" data-sitekey="RGKEY"></div>`)
	case "/dl/arq.bin":
		if cookie, _ := r.Cookie("rgs"); cookie == nil {
			http.Error(w, "sem sessão", http.StatusForbidden)
			return
		}
		http.ServeContent(w, r, "arq.bin", time.Time{}, bytes.NewReader(f.content))
	default:
		http.NotFound(w, r)
	}
}

func (f *rapidgatorFake) page(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: "rgs", Value: "sessao", Path: "/"})
	switch f.mode {
	case "removido":
		fmt.Fprint(w, "<html>File not found</html>")
	case "espera":
		fmt.Fprint(w, "<html><title>Download file arq.bin</title>Please wait 2 hours before the next download</html>")
	case "premium":
		fmt.Fprint(w, "<html><title>Download file grande.bin</title>File size: 2 GB. Download files up to 1 GB in free mode</html>")
	default:
		captcha := ""
		if f.mode == "captcha" {
			captcha = "var captchaUrl = '/download/captcha';"
		}
		fmt.Fprintf(w, `<html><title>Download file arq.bin</title>File size: 40 KB<script>var fid = 77; var startTimerUrl = '/download/AjaxStartTimer'; var getDownloadUrl = '/download/AjaxGetDownloadLink'; var secs = 0; %s</script></html>`, captcha)
	}
}

func addRapidgator(t *testing.T, mode string) (*Service, Item, error) {
	t.Helper()
	fake := newRapidgatorFake(t, mode)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("rapidgator", fake.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: "https://rapidgator.net/file/0a1b2c3d/arq.bin.html", DestDir: t.TempDir()})
	return service, item, err
}

func TestRapidgatorBaixaPeloFluxoGratuito(t *testing.T) {
	service, item, err := addRapidgator(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if item.Provider != "Rapidgator" || item.Filename != "arq.bin" || item.Size != 40*1024 {
		t.Fatalf("item: provider=%s nome=%s tamanho=%d", item.Provider, item.Filename, item.Size)
	}
	waitStatus(t, service, item.ID, "complete")
	data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath)
	if err != nil || len(data) != 40*1024 {
		t.Fatalf("arquivo: erro=%v tamanho=%d", err, len(data))
	}
}

// O host pede captcha na hora do link: o item espera com a chave; com o token, termina.
func TestRapidgatorCaptchaNaPaginaDeCaptcha(t *testing.T) {
	service, item, err := addRapidgator(t, "captcha")
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "waiting_captcha")
	got := mustItem(t, service, item.ID)
	if got.CaptchaSiteKey == nil || *got.CaptchaSiteKey != "RGKEY" {
		t.Fatalf("chave do captcha: %v", got.CaptchaSiteKey)
	}
	if err := service.SubmitCaptcha(item.ID, "tok-ok"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
}

func TestRapidgatorArquivoGrandeExigeContaPaga(t *testing.T) {
	service, item, err := addRapidgator(t, "premium")
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "error")
	if got := mustItem(t, service, item.ID); got.ErrorKind == nil || *got.ErrorKind != "premium" {
		t.Fatalf("tipo = %v", got.ErrorKind)
	}
}

// A página pede espera ("please wait 2 hours") já no Add: o erro vem com o tempo (7200 s) e o texto do Rust.
func TestRapidgatorEsperaPorIPApareceNoAdd(t *testing.T) {
	_, _, err := addRapidgator(t, "espera")
	if err == nil || !strings.HasPrefix(err.Error(), "RATE_LIMIT:7200:") {
		t.Fatalf("erro = %v", err)
	}
}

func TestRapidgatorArquivoRemovido(t *testing.T) {
	_, _, err := addRapidgator(t, "removido")
	if err == nil || !strings.HasPrefix(err.Error(), "REMOVED:Rapidgator:") {
		t.Fatalf("erro = %v", err)
	}
}
