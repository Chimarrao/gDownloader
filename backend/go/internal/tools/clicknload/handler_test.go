package clicknload

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestExtraiURLsDeTextoEB64 cobre o teste que existia no Rust: o campo urls
// em texto puro e o campo crypted em base64 entram juntos, sem duplicar.
func TestExtraiURLsDeTextoEB64(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("https://example.com/a.bin\nhttps://host.test/b.rar"))
	form := clickForm{
		URLs:    "https://example.org/c.mkv",
		Crypted: encoded,
	}

	urls := extractURLsFromForm(form)
	if len(urls) != 3 {
		t.Fatalf("veio %d URLs (%v), esperava 3", len(urls), urls)
	}
	want := map[string]bool{
		"https://example.com/a.bin": true,
		"https://host.test/b.rar":   true,
		"https://example.org/c.mkv": true,
	}
	for _, got := range urls {
		if !want[got] {
			t.Fatalf("URL inesperada veio %q", got)
		}
	}
}

// TestExtraiURLsTiraPontuacaoEDeduplica confere que parêntese/vírgula no fim
// do link não entram na URL e que o mesmo link repetido sai só uma vez.
func TestExtraiURLsTiraPontuacaoEDeduplica(t *testing.T) {
	form := clickForm{
		URLs: "veja (https://example.com/a.bin), e de novo https://example.com/a.bin.",
	}

	urls := extractURLsFromForm(form)
	if len(urls) != 1 || urls[0] != "https://example.com/a.bin" {
		t.Fatalf("veio %v, esperava só https://example.com/a.bin", urls)
	}
}

// TestJDCheckDevolveRespostaDoRust confere o corpo e os cabeçalhos do
// jdcheck.js, que o JDownloader lê para saber que o app está ativo.
func TestJDCheckDevolveRespostaDoRust(t *testing.T) {
	handler := NewHandler(nil, func(context.Context, []byte) (int, []byte) { return 200, nil })
	rec := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/jdcheck.js", nil)
	handler.ServeHTTP(rec, request)

	if rec.Code != http.StatusOK {
		t.Fatalf("status veio %d, esperava 200", rec.Code)
	}
	if rec.Header().Get("Content-Type") != "application/javascript; charset=utf-8" ||
		rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("cabeçalhos vieram %v, esperava JS e CORS *", rec.Header())
	}
	want := "jdownloader=true;\nvar jdownloader=true;\nvar jd=true;\n"
	if rec.Body.String() != want {
		t.Fatalf("corpo veio %q, esperava %q", rec.Body.String(), want)
	}
}

// TestFlashAddMandaLinksAoRoteador confere que cada URL vira um POST /downloads
// com as opções padrão e que a resposta de sucesso conta os adicionados.
func TestFlashAddMandaLinksAoRoteador(t *testing.T) {
	var payloads []addPayload
	handler := NewHandler(nil, func(_ context.Context, payload []byte) (int, []byte) {
		var parsed addPayload
		if err := json.Unmarshal(payload, &parsed); err != nil {
			t.Fatalf("payload inválido (%s): %v", payload, err)
		}
		payloads = append(payloads, parsed)
		return http.StatusCreated, []byte(`{"id":"x"}`)
	})

	form := url.Values{}
	form.Set("urls", "https://example.com/a.bin\nhttps://host.test/b.rar")
	request := httptest.NewRequest(http.MethodPost, "/flash/add", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request)

	if rec.Code != http.StatusOK || rec.Body.String() != "success\nadded=2" {
		t.Fatalf("veio %d %q, esperava 200 success added=2", rec.Code, rec.Body.String())
	}
	if len(payloads) != 2 {
		t.Fatalf("roteador recebeu %d links, esperava 2", len(payloads))
	}
	if payloads[0].DestDir != "~/Downloads" || payloads[0].MaxRetries != 2 || payloads[0].ParallelParts != 4 {
		t.Fatalf("opções padrão vieram %+v, esperava pasta ~/Downloads, 2 retries e 4 partes", payloads[0])
	}
}

// TestFlashAddSemURLRecusa confere a mensagem de erro quando o formulário não
// traz nenhum link reconhecível.
func TestFlashAddSemURLRecusa(t *testing.T) {
	handler := NewHandler(nil, func(context.Context, []byte) (int, []byte) { return 200, nil })
	request := httptest.NewRequest(http.MethodPost, "/flash/add", strings.NewReader("urls=texto+sem+link"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request)

	if rec.Code != http.StatusBadRequest ||
		rec.Body.String() != "Nenhuma URL reconhecida no payload Click'n'Load." {
		t.Fatalf("veio %d %q, esperava 400 com a mensagem do Rust", rec.Code, rec.Body.String())
	}
}

// TestFlashAddQuandoTodosFalham mostra o resumo de falhas: o status e o erro
// de cada URL que o roteador recusou.
func TestFlashAddQuandoTodosFalham(t *testing.T) {
	handler := NewHandler(nil, func(context.Context, []byte) (int, []byte) {
		return http.StatusBadRequest, []byte(`{"error":"URL não reconhecida"}`)
	})

	form := url.Values{}
	form.Set("urls", "https://example.com/a.bin")
	request := httptest.NewRequest(http.MethodPost, "/flash/addcrypted", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request)

	want := "Nenhuma URL pôde ser adicionada.\nhttps://example.com/a.bin (URL não reconhecida)"
	if rec.Code != http.StatusBadRequest || rec.Body.String() != want {
		t.Fatalf("veio %d %q, esperava 400 %q", rec.Code, rec.Body.String(), want)
	}
}
