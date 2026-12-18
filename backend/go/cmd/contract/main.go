package main

// Esta parte do comando contract é o executável em si: ele repete, contra um
// backend que já está rodando, as mesmas requisições que foram gravadas do Rust
// em testdata/ e confere se as respostas continuam iguais.
//
// Uso (de dentro de backend/go), com o app ou o front_e2e.py rodando:
//
//	go run ./cmd/contract -base http://127.0.0.1:PORTA
//	go run ./cmd/contract -base http://127.0.0.1:PORTA -only health
//
// O comando sai com código 1 se alguma resposta divergir do golden file. O
// arquivo compare.go tem a lógica de comparação (e é a mesma usada nos testes).

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// request descreve uma requisição gravada: o nome do golden file e o que enviar.
// Esta tabela é a MESMA do script tools/record-contract.sh; se uma mudar, a
// outra precisa mudar junto (o teste TestTodoGoldenTemUmaRequisicao avisa).
type request struct {
	name   string
	method string
	path   string
	body   string
}

// requests é a lista completa de requisições do contrato, na ordem de gravação.
var requests = []request{
	{"health", http.MethodGet, "/health", ""},
	{"providers", http.MethodGet, "/providers", ""},
	{"detect-mega", http.MethodGet, "/detect?url=https://mega.nz/file/abc", ""},
	{"detect-unknown", http.MethodGet, "/detect?url=https://example.com/arquivo.bin", ""},
	{"stats", http.MethodGet, "/stats/realtime", ""},
	{"packages", http.MethodGet, "/packages", ""},
	{"history", http.MethodGet, "/history", ""},
	{"history-hosts", http.MethodGet, "/history/hosts", ""},
	{"config-public", http.MethodGet, "/config/public", ""},
	{"legacy-migrations", http.MethodGet, "/config/legacy-migrations", ""},
	{"downloads-empty", http.MethodGet, "/downloads", ""},
	{"duplicates-empty", http.MethodGet, "/downloads/duplicates", ""},
	{"known-urls", http.MethodPost, "/downloads/known-urls", `{"urls":["https://example.com/a.bin"]}`},
	{"file-info-cache-stats", http.MethodGet, "/file-info/cache/stats", ""},
	{"intercept-status", http.MethodGet, "/intercept/status", ""},
	{"missing-download", http.MethodGet, "/downloads/nao-existe/events", ""},
}

// goldenRecord é o formato de cada arquivo de testdata/: o status HTTP e a
// resposta, ou como JSON (campo json) ou como texto cru (campo body).
type goldenRecord struct {
	Status int             `json:"status"`
	JSON   json.RawMessage `json:"json"`
	Body   string          `json:"body"`
}

// main lê as opções, roda cada requisição e termina com código 1 se alguma
// divergir.
func main() {
	base := flag.String("base", "", "endereço do backend, ex.: http://127.0.0.1:50000 (obrigatório)")
	dir := flag.String("dir", "cmd/contract/testdata", "pasta dos golden files")
	only := flag.String("only", "", "roda só a requisição com este nome")
	flag.Parse()

	if *base == "" {
		fmt.Fprintln(os.Stderr, "faltou -base: informe o endereço do backend que está rodando")
		os.Exit(2)
	}

	failures := 0
	ran := 0
	for _, item := range requests {
		if *only != "" && item.name != *only {
			continue
		}
		ran++
		if problem := check(strings.TrimRight(*base, "/"), *dir, item); problem != "" {
			failures++
			fmt.Printf("FALHA %-22s %s\n", item.name, problem)
			continue
		}
		fmt.Printf("OK    %s\n", item.name)
	}
	fmt.Printf("\n%d requisições, %d divergências\n", ran, failures)
	if failures > 0 {
		os.Exit(1)
	}
}

// check executa uma requisição contra o backend e compara com o golden file.
// Devolve "" se bateu, ou a descrição da divergência.
func check(base, dir string, item request) string {
	raw, err := LoadGolden(dir, item.name)
	if err != nil {
		return "golden file ilegível: " + err.Error()
	}
	var want goldenRecord
	if err := json.Unmarshal(raw, &want); err != nil {
		return "golden file inválido: " + err.Error()
	}

	status, got, err := send(base, item)
	if err != nil {
		return "requisição falhou: " + err.Error()
	}
	if status != want.Status {
		return fmt.Sprintf("status %d, o golden esperava %d", status, want.Status)
	}

	expected := []byte(want.Body)
	if len(want.JSON) > 0 {
		expected = want.JSON
	}
	if equal, diff := Equal(got, expected); !equal {
		return "resposta diferente:\n" + diff
	}
	return ""
}

// send faz a requisição HTTP e devolve o status e o corpo da resposta.
func send(base string, item request) (int, []byte, error) {
	var payload io.Reader
	if item.body != "" {
		payload = strings.NewReader(item.body)
	}
	req, err := http.NewRequest(item.method, base+item.path, payload)
	if err != nil {
		return 0, nil, fmt.Errorf("montar requisição: %w", err)
	}
	if item.body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("enviar requisição: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("ler resposta: %w", err)
	}
	return resp.StatusCode, body, nil
}
