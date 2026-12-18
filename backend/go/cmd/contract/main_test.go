package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A tabela de requisições (main.go) e os golden files (testdata/) têm que andar
// juntos: golden sem requisição nunca é conferido, requisição sem golden nunca passa.
func TestTodoGoldenTemUmaRequisicao(t *testing.T) {
	names, err := Names("testdata")
	if err != nil {
		t.Fatal(err)
	}
	inTable := map[string]bool{}
	for _, item := range requests {
		inTable[item.name] = true
	}
	inFiles := map[string]bool{}
	for _, name := range names {
		inFiles[name] = true
		if !inTable[name] {
			t.Errorf("golden %q não tem requisição na tabela de main.go", name)
		}
	}
	for name := range inTable {
		if !inFiles[name] {
			t.Errorf("requisição %q não tem golden file em testdata/", name)
		}
	}
}

// fakeBackend responde sempre o mesmo status e corpo, para testar o check.
func fakeBackend(status int, body string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func TestCheckAceitaRespostaIgualAoGolden(t *testing.T) {
	// O golden "health" é {"status":200,"json":{"status":"ok", ...}}; a versão
	// e outros campos voláteis são ignorados na comparação.
	server := fakeBackend(http.StatusOK, `{"status":"ok","version":"qualquer"}`)
	defer server.Close()

	item := request{"health", http.MethodGet, "/health", ""}
	if problem := check(server.URL, "testdata", item); problem != "" {
		t.Fatalf("resposta igual ao golden devia passar, veio: %s", problem)
	}
}

func TestCheckPegaStatusDiferente(t *testing.T) {
	server := fakeBackend(http.StatusInternalServerError, `{"status":"ok"}`)
	defer server.Close()

	problem := check(server.URL, "testdata", request{"health", http.MethodGet, "/health", ""})
	if !strings.Contains(problem, "status 500") {
		t.Fatalf("devia acusar o status 500, veio: %q", problem)
	}
}

func TestCheckPegaConteudoDiferente(t *testing.T) {
	server := fakeBackend(http.StatusOK, `{"status":"quebrado"}`)
	defer server.Close()

	problem := check(server.URL, "testdata", request{"health", http.MethodGet, "/health", ""})
	if !strings.Contains(problem, "resposta diferente") {
		t.Fatalf("devia acusar conteúdo diferente, veio: %q", problem)
	}
}
