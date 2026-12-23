package engine

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// moondlFake imita o fluxo do MoonDL (XFileSharing): página do arquivo, formulário download1,
// formulário download2 (que redireciona para o arquivo) e o arquivo, que exige o cookie da sessão
// e o Referer. mode escolhe o que a página do download1 mostra.
type moondlFake struct {
	*httptest.Server
	mode     string // "", "captcha", "premium", "limite", "removido"
	content  []byte
	fileHits atomic.Int32
}

func newMoondlFake(t *testing.T, mode string, content []byte) *moondlFake {
	t.Helper()
	fake := &moondlFake{mode: mode, content: content}
	fake.Server = httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(fake.Close)
	return fake
}

func (f *moondlFake) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/AbCd1234Xy" && r.Method == http.MethodGet:
		if f.mode == "removido" {
			fmt.Fprint(w, "<html>File Not Found</html>")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "xfss", Value: "sessao-moon", Path: "/"})
		fmt.Fprintf(w, `<html><title>Download filme.bin - MoonDL</title><input type="hidden" name="fname" value="filme.bin"><input type="hidden" name="usr_login" value=""><p>File size: %d KB</p></html>`, len(f.content)/1024)
	case r.URL.Path == "/AbCd1234Xy" && r.Method == http.MethodPost:
		_ = r.ParseForm()
		if r.PostForm.Get("op") == "download1" {
			f.step1(w)
			return
		}
		f.step2(w, r)
	case r.URL.Path == "/files/filme.bin":
		cookie, _ := r.Cookie("xfss")
		if cookie == nil || cookie.Value != "sessao-moon" || !strings.Contains(r.Header.Get("Referer"), "/AbCd1234Xy") {
			http.Error(w, "sem sessão", http.StatusForbidden)
			return
		}
		f.fileHits.Add(1)
		http.ServeContent(w, r, "filme.bin", time.Time{}, bytes.NewReader(f.content))
	default:
		http.NotFound(w, r)
	}
}

func (f *moondlFake) step1(w http.ResponseWriter) {
	switch f.mode {
	case "premium":
		fmt.Fprint(w, `<div class="err">You can download files up to 1000 MB only.<br>Upgrade your account to download bigger files.</div>`)
	case "limite":
		fmt.Fprint(w, `<div class="err">You have to wait 10 minutes before your next download.</div>`)
	default:
		captcha := ""
		if f.mode == "captcha" {
			captcha = `<div class="g-recaptcha" data-sitekey="SITEKEY123"></div>`
		}
		fmt.Fprintf(w, `<form><input type="hidden" name="op" value="download2"><input type="hidden" name="id" value="AbCd1234Xy"><input type="hidden" name="rand" value="r4nd"><input type="hidden" name="fname" value="filme.bin"><input type="hidden" name="method_free" value="1"><span class="seconds">0</span>%s</form>`, captcha)
	}
}

func (f *moondlFake) step2(w http.ResponseWriter, r *http.Request) {
	cookie, _ := r.Cookie("xfss")
	if cookie == nil || r.PostForm.Get("rand") != "r4nd" || (f.mode == "captcha" && r.PostForm.Get("g-recaptcha-response") != "tok-resolvido") {
		fmt.Fprint(w, `<div class="err">Wrong captcha</div>`)
		return
	}
	http.Redirect(w, r, f.URL+"/files/filme.bin", http.StatusFound)
}

func moondlContent() []byte { return teraboxContent(50*1024, 3) }

func addMoondl(t *testing.T, mode string) (*Service, *moondlFake, Item) {
	t.Helper()
	fake := newMoondlFake(t, mode, moondlContent())
	service := New(openEngineDB(t), 1)
	service.setAPIBase("moondl", fake.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: "https://moondl.com/AbCd1234Xy", DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return service, fake, item
}

// Fluxo completo: página, os dois formulários, o redirecionamento e o arquivo com a sessão e o Referer.
func TestMoonDLBaixaPeloFormulario(t *testing.T) {
	service, fake, item := addMoondl(t, "")
	if item.Provider != "MoonDL" || item.Filename != "filme.bin" || item.Size != 50*1024 {
		t.Fatalf("item: provider=%s nome=%s tamanho=%d", item.Provider, item.Filename, item.Size)
	}
	waitStatus(t, service, item.ID, "complete")
	data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath)
	if err != nil || !bytes.Equal(data, moondlContent()) || fake.fileHits.Load() == 0 {
		t.Fatalf("arquivo: erro=%v, pedidos ao arquivo=%d", err, fake.fileHits.Load())
	}
}

// O site pede captcha: o item espera com a chave do site; com o token resolvido, termina.
func TestMoonDLPedeCaptchaEContinuaComOToken(t *testing.T) {
	service, _, item := addMoondl(t, "captcha")
	waitStatus(t, service, item.ID, "waiting_captcha")
	got := mustItem(t, service, item.ID)
	if got.CaptchaSiteKey == nil || *got.CaptchaSiteKey != "SITEKEY123" || got.CaptchaType == nil || *got.CaptchaType != "recaptcha2" {
		t.Fatalf("captcha: chave=%v tipo=%v", got.CaptchaSiteKey, got.CaptchaType)
	}
	if err := service.SubmitCaptcha(item.ID, "tok-resolvido"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
}

func TestMoonDLArquivoGrandeExigeContaPaga(t *testing.T) {
	service, _, item := addMoondl(t, "premium")
	waitStatus(t, service, item.ID, "error")
	got := mustItem(t, service, item.ID)
	if got.ErrorKind == nil || *got.ErrorKind != "premium" || got.RetryCount != 0 {
		t.Fatalf("tipo=%v tentativas=%d", got.ErrorKind, got.RetryCount)
	}
}

func TestMoonDLLimiteDeEsperaReagendaATentativa(t *testing.T) {
	service, _, item := addMoondl(t, "limite")
	waitStatus(t, service, item.ID, "rate_limited")
	if got := mustItem(t, service, item.ID); got.RetryAt == nil {
		t.Fatalf("faltou o horário da nova tentativa")
	}
}

func TestMoonDLArquivoApagadoNaoEntraNaFila(t *testing.T) {
	fake := newMoondlFake(t, "removido", moondlContent())
	service := New(openEngineDB(t), 1)
	service.setAPIBase("moondl", fake.URL)
	_, err := service.Add(context.Background(), AddRequest{URL: "https://moondl.com/AbCd1234Xy", DestDir: t.TempDir()})
	if err == nil || !strings.HasPrefix(err.Error(), "REMOVED:MoonDL:") {
		t.Fatalf("erro = %v", err)
	}
}
