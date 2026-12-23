package engine

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// bruploadFake imita o BRUpload: página do arquivo, os passos download1 e download2 (com a contagem
// regressiva), o captcha, a pasta e o arquivo (que exige o cookie da sessão). O arquivo AbCd12345
// mostra o tamanho na página; o ZyXw98765 só o revela depois do passo download1.
type bruploadFake struct {
	*httptest.Server
	mode     string
	contents map[string][]byte
}

func newBruploadFake(t *testing.T, mode string) *bruploadFake {
	t.Helper()
	fake := &bruploadFake{mode: mode, contents: map[string][]byte{"AbCd12345": teraboxContent(20*1024, 6), "ZyXw98765": teraboxContent(10*1024, 7)}}
	fake.Server = httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(fake.Close)
	return fake
}

func (f *bruploadFake) serve(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(r.URL.Path, "/")
	code := strings.TrimPrefix(path, "d/")
	switch {
	case path == "users/dono/55":
		fmt.Fprint(w, `<html><title>Minha Pasta</title>
			<a href="https://brupload.net/AbCd12345">um</a> <a href="/d/ZyXw98765">dois</a>
			<a href="https://brupload.net/AbCd12345">repetido</a> <a href="/login.html">entrar</a></html>`)
	case strings.HasPrefix(path, "dl/"):
		cookie, _ := r.Cookie("bru")
		data := f.contents[strings.TrimPrefix(path, "dl/")]
		if cookie == nil || data == nil {
			http.Error(w, "sem sessão", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "arq", time.Time{}, bytes.NewReader(data))
	case f.contents[code] == nil:
		http.NotFound(w, r)
	case r.Method == http.MethodPost:
		f.step(w, r, code)
	default:
		http.SetCookie(w, &http.Cookie{Name: "bru", Value: "sessao-br", Path: "/"})
		size := ""
		if code == "AbCd12345" {
			size = fmt.Sprintf(`<span class="statd">Size</span><span>%d KB</span>`, len(f.contents[code])/1024)
		}
		fmt.Fprintf(w, `<html><title>Download nome-%s.bin</title>%s
			<input type="hidden" name="fname" value="nome-%s.bin"><input type="hidden" name="usr_login" value=""></html>`, code, size, code)
	}
}

// step atende o formulário: download1 devolve a contagem e o formulário do passo seguinte;
// download2 devolve o link (ou o captcha, ou o limite da conta grátis).
func (f *bruploadFake) step(w http.ResponseWriter, r *http.Request, code string) {
	_ = r.ParseForm()
	if r.PostForm.Get("op") == "download1" {
		captcha := ""
		if f.mode == "captcha" {
			captcha = `<div class="g-recaptcha" data-sitekey="BRKEY"></div>`
		}
		if f.mode == "limite" {
			fmt.Fprint(w, `<div class="err">You can download files up to 500 Mb only.<br>Upgrade your account</div>`)
			return
		}
		fmt.Fprintf(w, `<html>Size: %d KB <span class="seconds">0</span>%s
			<input type="hidden" name="op" value="download2"><input type="hidden" name="id" value="%s">
			<input type="hidden" name="rand" value="r1"><input type="hidden" name="fname" value="nome-%s.bin"></html>`,
			len(f.contents[code])/1024, captcha, code, code)
		return
	}
	if r.PostForm.Get("rand") != "r1" {
		fmt.Fprint(w, `<div class="err">Wrong rand</div>`)
		return
	}
	if f.mode == "captcha" && r.PostForm.Get("g-recaptcha-response") != "tok-ok" {
		fmt.Fprint(w, `<div class="g-recaptcha" data-sitekey="BRKEY"></div>`)
		return
	}
	if f.mode == "redirect" {
		http.Redirect(w, r, "/dl/"+code, http.StatusFound)
		return
	}
	fmt.Fprintf(w, `<html><a href="%s/dl/%s" class="btn downloadbtn">Baixar</a></html>`, f.URL, code)
}

func addBrupload(t *testing.T, fake *bruploadFake, url string, selected []string) (*Service, Item, error) {
	t.Helper()
	service := New(openEngineDB(t), 1)
	service.setAPIBase("brupload", fake.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: url, DestDir: t.TempDir(), SelectedChildren: selected})
	return service, item, err
}

// Arquivo: página, download1, contagem, download2 e o arquivo com a sessão.
func TestBruploadArquivoBaixaPelosDoisPassos(t *testing.T) {
	fake := newBruploadFake(t, "")
	service, item, err := addBrupload(t, fake, "https://brupload.net/AbCd12345", nil)
	if err != nil {
		t.Fatal(err)
	}
	if item.Provider != "BRUpload" || item.Filename != "nome-AbCd12345.bin" || item.Size != 20*1024 {
		t.Fatalf("item: provider=%s nome=%s tamanho=%d", item.Provider, item.Filename, item.Size)
	}
	waitStatus(t, service, item.ID, "complete")
	if data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath); err != nil || !bytes.Equal(data, fake.contents["AbCd12345"]) {
		t.Fatalf("arquivo difere (erro %v)", err)
	}
}

// Quando a página não mostra o tamanho, o passo download1 o revela já no Add.
func TestBruploadTamanhoVemDoPassoDownload1(t *testing.T) {
	_, item, err := addBrupload(t, newBruploadFake(t, ""), "https://brupload.net/d/ZyXw98765", nil)
	if err != nil {
		t.Fatal(err)
	}
	if item.Size != 10*1024 {
		t.Fatalf("tamanho = %d", item.Size)
	}
}

// O site pode devolver o link como redirecionamento em vez de página com botão.
func TestBruploadAceitaRedirecionamentoNoSegundoPasso(t *testing.T) {
	fake := newBruploadFake(t, "redirect")
	service, item, err := addBrupload(t, fake, "https://brupload.net/AbCd12345", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
}

func TestBruploadPastaBaixaOsArquivosEAceitaSelecao(t *testing.T) {
	fake := newBruploadFake(t, "")
	service, item, err := addBrupload(t, fake, "https://brupload.net/users/dono/55", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !item.IsFolder || item.Filename != "Minha Pasta" || len(item.Children) != 2 || item.Size != 30*1024 {
		t.Fatalf("pasta: %v %s filhos=%d tamanho=%d", item.IsFolder, item.Filename, len(item.Children), item.Size)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	for code, name := range map[string]string{"AbCd12345": "nome-AbCd12345.bin", "ZyXw98765": "nome-ZyXw98765.bin"} {
		if data, err := os.ReadFile(filepath.Join(got.DestPath, name)); err != nil || !bytes.Equal(data, fake.contents[code]) {
			t.Errorf("%s: erro %v", name, err)
		}
	}
	service2, item2, err := addBrupload(t, fake, "https://brupload.net/users/dono/55", []string{"https://brupload.net/ZyXw98765"})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service2, item2.ID, "complete")
	if _, err := os.Stat(filepath.Join(mustItem(t, service2, item2.ID).DestPath, "nome-AbCd12345.bin")); !os.IsNotExist(err) {
		t.Fatalf("o primeiro não foi marcado: %v", err)
	}
}

func TestBruploadSelecaoQueNaoCasaFalha(t *testing.T) {
	_, _, err := addBrupload(t, newBruploadFake(t, ""), "https://brupload.net/users/dono/55", []string{"https://brupload.net/zzzzzzzzz"})
	if err == nil || !strings.Contains(err.Error(), "Pasta do BRUpload vazia ou sem arquivos acessíveis") {
		t.Fatalf("erro = %v", err)
	}
}

// O captcha do passo 1: o item espera com a chave; com o token, o passo 2 libera o link.
func TestBruploadCaptchaEsperaOTokenETermina(t *testing.T) {
	service, item, err := addBrupload(t, newBruploadFake(t, "captcha"), "https://brupload.net/AbCd12345", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "waiting_captcha")
	got := mustItem(t, service, item.ID)
	if got.CaptchaSiteKey == nil || *got.CaptchaSiteKey != "BRKEY" {
		t.Fatalf("chave do captcha: %v", got.CaptchaSiteKey)
	}
	if err := service.SubmitCaptcha(item.ID, "tok-ok"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
}

// "Você só baixa até X MB" é o limite da conta grátis: erro definitivo do tipo premium (antes o
// app tentava o mesmo arquivo para sempre).
func TestBruploadLimiteDaContaGratisEPermanente(t *testing.T) {
	service, item, err := addBrupload(t, newBruploadFake(t, "limite"), "https://brupload.net/AbCd12345", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "error")
	if got := mustItem(t, service, item.ID); got.ErrorKind == nil || *got.ErrorKind != "premium" {
		t.Fatalf("tipo = %v", got.ErrorKind)
	}
}
