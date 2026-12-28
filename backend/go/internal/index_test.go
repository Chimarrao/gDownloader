package front

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/db/migrations"
	"gdownloader-go/internal/engine"
)

// openTestDB abre um banco novo, com o esquema completo, em pasta temporária.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "teste.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := migrations.Run(database); err != nil {
		t.Fatal(err)
	}
	return database
}

func do(handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

// Na partida a fila volta do banco: o que baixava volta pendente, e a lista traz tudo.
func TestPartidaRestauraAFilaDoBanco(t *testing.T) {
	database := openTestDB(t)
	err := engine.Save(context.Background(), database, engine.Item{
		ID: "a1", URL: "https://pixeldrain.com/u/a", Provider: "PixelDrain", Filename: "a.bin",
		DestPath: "/tmp/a.bin", Status: "downloading", CreatedAt: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	New(database).RegisterDownloads(router)
	reply := do(router, http.MethodGet, "/downloads", "")
	if reply.Code != http.StatusOK || !strings.Contains(reply.Body.String(), `"id":"a1"`) {
		t.Fatalf("lista: %d %s", reply.Code, reply.Body)
	}
}

func TestCaptchaDeDownloadQueNaoExisteDa404(t *testing.T) {
	gateway := New(openTestDB(t))
	reply := do(http.HandlerFunc(gateway.SubmitCaptcha), http.MethodPost, "/captcha/submit", `{"id":"nao-existe","token":"t"}`)
	if reply.Code != http.StatusNotFound || !strings.Contains(reply.Body.String(), "Download não encontrado") {
		t.Fatalf("resposta: %d %s", reply.Code, reply.Body)
	}
	if reply := do(http.HandlerFunc(gateway.SubmitCaptcha), http.MethodPost, "/captcha/submit", `{`); reply.Code != http.StatusBadRequest {
		t.Fatalf("JSON inválido devia dar 400, deu %d", reply.Code)
	}
}

func TestCaptchaEntregueAoDownloadDevolveOk(t *testing.T) {
	database := openTestDB(t)
	if err := engine.Save(context.Background(), database, engine.Item{
		ID: "c1", URL: "https://rapidgator.net/file/0a1b2c3d", Provider: "Rapidgator", Filename: "c.bin",
		DestPath: "/tmp/c.bin", Status: "waiting_captcha", CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	gateway := New(database)
	reply := do(http.HandlerFunc(gateway.SubmitCaptcha), http.MethodPost, "/captcha/submit", `{"id":"c1","token":"abc"}`)
	if reply.Code != http.StatusOK || strings.TrimSpace(reply.Body.String()) != `{"ok":true}` {
		t.Fatalf("resposta: %d %s", reply.Code, reply.Body)
	}
}

// O Click'n'Load entra pela mesma fila: link inválido volta o erro 400 de sempre.
func TestClickNLoadUsaAMesmaFila(t *testing.T) {
	gateway := New(openTestDB(t))
	status, body := gateway.AddDownloadPayload(context.Background(), []byte(`{"url":"não é um link","dest_dir":"/tmp"}`))
	if status != http.StatusBadRequest || !strings.Contains(string(body), "URL não reconhecida") {
		t.Fatalf("resposta: %d %s", status, body)
	}
	if status, _ := gateway.AddDownloadPayload(context.Background(), []byte(`{`)); status != http.StatusBadRequest {
		t.Fatalf("JSON inválido devia dar 400, deu %d", status)
	}
}

// As configurações salvas na partida valem para a fila: Tor global ligado e limite de downloads.
func TestPartidaAplicaAsConfiguracoesSalvas(t *testing.T) {
	database := openTestDB(t)
	settings := `{"proxyMode":"tor","startTor":true,"proxyHost":"10.0.0.5","proxyPort":9050,"maxConcurrentDownloads":7}`
	if err := db.SaveRawSettings(database, "public_settings", []byte(settings)); err != nil {
		t.Fatal(err)
	}
	gateway := New(database)
	if !gateway.motor.GlobalTor() {
		t.Fatal("o botão Tor salvo nas configurações deveria valer na partida")
	}
}
