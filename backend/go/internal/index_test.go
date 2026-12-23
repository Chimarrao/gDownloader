package front

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/engine"
)

// fakeRust é um Rust de mentira: guarda o que recebeu e responde com um
// corpo fixo, para os testes verem quem foi chamado e com o quê.
type fakeRust struct {
	server *httptest.Server
	mu     sync.Mutex
	calls  []string
	bodies []string
}

func newFakeRust(t *testing.T, respond http.HandlerFunc) *fakeRust {
	t.Helper()
	fake := &fakeRust{}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fake.mu.Lock()
		fake.calls = append(fake.calls, r.Method+" "+r.URL.RequestURI())
		fake.bodies = append(fake.bodies, string(body))
		fake.mu.Unlock()
		respond(w, r)
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeRust) port(t *testing.T) int {
	t.Helper()
	parsed, err := url.Parse(f.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func (f *fakeRust) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func replyJSON(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func do(handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(method, target, strings.NewReader(body)))
	return rec
}

func TestRepasseEntregaAoRustSemCabecalhosCORSDuplicados(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusAccepted, `{"origem":"rust"}`))
	legacy := NewLegacy(rust.port(t))

	rec := do(legacy, http.MethodPost, "/downloads?x=1", `{"url":"u"}`)

	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), "rust") {
		t.Fatalf("resposta do Rust devia passar intacta: %d %s", rec.Code, rec.Body.String())
	}
	if rust.calls[0] != "POST /downloads?x=1" || rust.bodies[0] != `{"url":"u"}` {
		t.Fatalf("o Rust devia receber método, caminho e corpo: %v %v", rust.calls, rust.bodies)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("o CORS do Rust devia ser descartado (o Go põe o dele), veio %q", got)
	}
}

func TestSemRustAsRotasLegadasRespondem503ETrocaDePortaFunciona(t *testing.T) {
	legacy := NewLegacy(0)
	if rec := do(legacy, http.MethodGet, "/downloads", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("sem Rust devia ser 503, veio %d", rec.Code)
	}

	rust := newFakeRust(t, replyJSON(http.StatusOK, `[]`))
	legacy.SetPort(rust.port(t))
	if rec := do(legacy, http.MethodGet, "/downloads", ""); rec.Code != http.StatusOK {
		t.Fatalf("depois de avisar a porta devia repassar, veio %d", rec.Code)
	}
}

func TestPortaDoRustSoMudaComOTokenCerto(t *testing.T) {
	legacy := NewLegacy(0)
	handler := legacy.LegacyPortHandler("segredo")

	denied := httptest.NewRecorder()
	handler(denied, httptest.NewRequest(http.MethodPost, "/internal/legacy-port", strings.NewReader(`{"port":4000}`)))
	if denied.Code != http.StatusForbidden || legacy.Port() != 0 {
		t.Fatalf("sem token a porta não pode mudar: %d porta=%d", denied.Code, legacy.Port())
	}

	allowed := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/internal/legacy-port", strings.NewReader(`{"port":4000}`))
	request.Header.Set("X-Helper-Token", "segredo")
	handler(allowed, request)
	if allowed.Code != http.StatusNoContent || legacy.Port() != 4000 {
		t.Fatalf("com token a porta devia mudar: %d porta=%d", allowed.Code, legacy.Port())
	}

	noToken := NewLegacy(0).LegacyPortHandler("")
	rec := httptest.NewRecorder()
	noToken(rec, httptest.NewRequest(http.MethodPost, "/internal/legacy-port", strings.NewReader(`{"port":1}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("sem token configurado a rota recusa tudo, veio %d", rec.Code)
	}
}

func TestEscritaDeConfigChegaAosDoisEDevolveARespostaDoRust(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusNoContent, ``))
	gateway := New(NewLegacy(rust.port(t)))
	var goBody string
	handler := gateway.BothBackends(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		goBody = string(raw)
		w.WriteHeader(http.StatusOK)
	})

	rec := do(handler, http.MethodPost, "/config/tor-runtime", `{"socks_port":9150}`)

	if goBody != `{"socks_port":9150}` || rust.bodies[0] != `{"socks_port":9150}` {
		t.Fatalf("os dois deviam receber o mesmo corpo: go=%q rust=%q", goBody, rust.bodies[0])
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("a resposta devia ser a do Rust (204), veio %d", rec.Code)
	}
}

func TestEscritaDeConfigSemRustFicaComARespostaDoGo(t *testing.T) {
	gateway := New(NewLegacy(0))
	handler := gateway.BothBackends(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	if rec := do(handler, http.MethodPost, "/config/public", `{}`); rec.Code != http.StatusTeapot {
		t.Fatalf("sem Rust devia valer a resposta do Go, veio %d", rec.Code)
	}
}

func TestFileInfoEscolheOBackendPeloHost(t *testing.T) {
	cases := []struct {
		name       string
		target     string
		goStatus   int
		goBody     string
		wantRust   bool
		wantStatus int
	}{
		{"host que o Go não completa vai ao Rust", "/file-info?url=https://brupload.net/abcd1234efgh", 200, `{"go":1}`, true, 200},
		{"host do Go fica no Go", "/file-info?url=https://pixeldrain.com/u/a", 200, `{"go":1}`, false, 200},
		{"link direto de host desconhecido vai ao Go (o Rust não conhece mais)", "/file-info?url=https://dl.jubaget.com/download/5fb7/filme.mkv", 200, `{"go":1}`, false, 200},
		{"link direto http sem tls também vai ao Go", "/file-info?url=http://servidor.exemplo.com/arquivo.zip", 200, `{"go":1}`, false, 200},
		{"texto que não é link continua no Rust (que responde o 400 de sempre)", "/file-info?url=nao-e-um-link", 200, `{"go":1}`, true, 200},
		{"erro de sessão do YouTube volta à interface (o Rust não lê mais o YouTube)", "/file-info?url=https://youtu.be/a", 500, `{"error":"Sign in to confirm"}`, false, 500},
		{"erro comum do Go não é escondido", "/file-info?url=https://gofile.io/d/a", 502, `{"error":"fora do ar"}`, false, 502},
		{"rota desconhecida no Go cai no Rust", "/file-info?url=https://gofile.io/d/a", 404, ``, true, 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rust := newFakeRust(t, replyJSON(http.StatusOK, `{"rust":1}`))
			gateway := New(NewLegacy(rust.port(t)))
			handler := gateway.FileInfo(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.goStatus)
				_, _ = io.WriteString(w, tc.goBody)
			})

			rec := do(handler, http.MethodGet, tc.target, "")

			if (rust.callCount() == 1) != tc.wantRust {
				t.Fatalf("Rust chamado=%v, esperado %v", rust.callCount() == 1, tc.wantRust)
			}
			if rec.Code != tc.wantStatus {
				t.Fatalf("status %d, esperado %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

// fakeEngine é um motor de mentira com uma fila fixa.
type fakeEngine struct {
	owned map[string]bool
	ids   map[string]bool
	hits  []string
	items []engine.Item
}

func (e *fakeEngine) OwnsURL(rawURL string) bool { return e.owned[rawURL] }
func (e *fakeEngine) Has(id string) bool         { return e.ids[id] }
func (e *fakeEngine) List() []engine.Item {
	if e.items != nil {
		return e.items
	}
	return []engine.Item{{ID: "go-1", Provider: "PixelDrain", Status: "downloading"}}
}
func (e *fakeEngine) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.hits = append(e.hits, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/downloads/pause-all":
			_, _ = io.WriteString(w, `{"paused":2}`)
		case "/downloads/resume-all":
			_, _ = io.WriteString(w, `{"resumed":1}`)
		default:
			_, _ = io.WriteString(w, `{"origem":"go"}`)
		}
	})
}

func downloadsRouter(t *testing.T, rust *fakeRust, motor Engine) http.Handler {
	t.Helper()
	gateway := New(NewLegacy(rust.port(t)))
	router := mux.NewRouter()
	gateway.RegisterDownloads(router, motor)
	router.PathPrefix("/").Handler(gateway.Legacy())
	return router
}

func TestDownloadNovoVaiParaQuemEDonoDoHost(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusOK, `{"origem":"rust"}`))
	motor := &fakeEngine{owned: map[string]bool{"https://pixeldrain.com/u/a": true}, ids: map[string]bool{}}
	router := downloadsRouter(t, rust, motor)

	owned := do(router, http.MethodPost, "/downloads", `{"url":"https://pixeldrain.com/u/a","dest_dir":"/tmp"}`)
	other := do(router, http.MethodPost, "/downloads", `{"url":"https://mega.nz/file/x","dest_dir":"/tmp"}`)

	if !strings.Contains(owned.Body.String(), `"go"`) || len(motor.hits) != 1 {
		t.Fatalf("link do host do motor devia ir ao motor: %s", owned.Body.String())
	}
	if !strings.Contains(other.Body.String(), `"rust"`) {
		t.Fatalf("link de outro host devia ir ao Rust: %s", other.Body.String())
	}
	if rust.bodies[0] != `{"url":"https://mega.nz/file/x","dest_dir":"/tmp"}` {
		t.Fatalf("o corpo devia chegar inteiro ao Rust: %q", rust.bodies[0])
	}
}

func TestListaJuntaAFilaDoRustComADoMotor(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusOK, `[{"id":"rust-1","provider":"Mega"}]`))
	router := downloadsRouter(t, rust, &fakeEngine{ids: map[string]bool{}})

	rec := do(router, http.MethodGet, "/downloads", "")

	var items []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatalf("lista inválida: %v (%s)", err, rec.Body.String())
	}
	if len(items) != 2 || items[0]["id"] != "rust-1" || items[1]["id"] != "go-1" {
		t.Fatalf("a lista devia ter o item do Rust e o do motor: %v", items)
	}
}

func TestListaComRustComFalhaDevolveOErroEmVezDeListaParcial(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusInternalServerError, `{"error":"quebrou"}`))
	router := downloadsRouter(t, rust, &fakeEngine{ids: map[string]bool{}})

	if rec := do(router, http.MethodGet, "/downloads", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("a falha do Rust devia aparecer, veio %d", rec.Code)
	}
}

func TestAcaoSobreUmIdVaiParaQuemTemOId(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusNoContent, ``))
	motor := &fakeEngine{ids: map[string]bool{"go-1": true}}
	router := downloadsRouter(t, rust, motor)

	do(router, http.MethodPost, "/downloads/go-1/pause", "")
	do(router, http.MethodPost, "/downloads/rust-9/pause", "")
	do(router, http.MethodDelete, "/downloads/go-1/remove", "")

	if len(motor.hits) != 2 || motor.hits[0] != "POST /downloads/go-1/pause" {
		t.Fatalf("ações do id do motor deviam ficar no motor: %v", motor.hits)
	}
	if rust.callCount() != 1 || rust.calls[0] != "POST /downloads/rust-9/pause" {
		t.Fatalf("ação do id do Rust devia ir ao Rust: %v", rust.calls)
	}
}

func TestPausarTudoEIrParaOsDoisBackends(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusOK, `{"paused":3}`))
	motor := &fakeEngine{ids: map[string]bool{}}
	router := downloadsRouter(t, rust, motor)

	rec := do(router, http.MethodPost, "/downloads/pause-all", "")

	if len(motor.hits) != 1 || rust.callCount() != 1 {
		t.Fatalf("pause-all devia chegar aos dois: motor=%v rust=%v", motor.hits, rust.calls)
	}
	if !strings.Contains(rec.Body.String(), `"paused":5`) {
		t.Fatalf("a resposta devia somar motor (2) e Rust (3): %s", rec.Body.String())
	}
}

func TestPausarTudoSomaAsContagensDosDoisBackends(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusOK, `{"paused":3}`))
	motor := &fakeEngine{ids: map[string]bool{}}
	router := downloadsRouter(t, rust, motor)

	rec := do(router, http.MethodPost, "/downloads/pause-all", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"paused":5`) {
		t.Fatalf("esperava paused somado 3+2=5, veio %d %s", rec.Code, rec.Body.String())
	}

	resumeRust := newFakeRust(t, replyJSON(http.StatusOK, `{"resumed":4}`))
	router = downloadsRouter(t, resumeRust, motor)
	rec = do(router, http.MethodPost, "/downloads/resume-all", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"resumed":5`) {
		t.Fatalf("esperava resumed somado 4+1=5, veio %d %s", rec.Code, rec.Body.String())
	}
}

func TestKnownURLsJuntaAFilaDoMotorComAFilaDoRust(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusOK, `{"known":{"https://mega.nz/file/a":{"location":"queue","status":"Pending","filename":"a.bin"},"https://exemplo.com/x":{"location":"history","status":"Complete","filename":"antigo.bin"}}}`))
	motor := &fakeEngine{ids: map[string]bool{}, items: []engine.Item{
		{ID: "go-1", URL: "https://exemplo.com/x#sha256=abc", Status: "downloading", Filename: "x.bin"},
	}}
	router := downloadsRouter(t, rust, motor)

	body := `{"urls":["https://mega.nz/file/a","https://exemplo.com/x","https://novo.com/y"]}`
	rec := do(router, http.MethodPost, "/downloads/known-urls", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var parsed struct {
		Known map[string]struct {
			Location string `json:"location"`
			Status   string `json:"status"`
			Filename string `json:"filename"`
		} `json:"known"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	mega := parsed.Known["https://mega.nz/file/a"]
	if mega.Location != "queue" || mega.Filename != "a.bin" {
		t.Fatalf("item da fila do Rust devia ficar: %+v", mega)
	}
	// O motor tem o mesmo link em queue (sem fragmento); vence o histórico do Rust.
	motorEntry := parsed.Known["https://exemplo.com/x"]
	if motorEntry.Location != "queue" || motorEntry.Status != "Downloading" || motorEntry.Filename != "x.bin" {
		t.Fatalf("fila do motor devia vencer o histórico: %+v", motorEntry)
	}
	if _, found := parsed.Known["https://novo.com/y"]; found {
		t.Fatal("URL desconhecida não devia aparecer")
	}
}

func TestKnownURLsSomaMotorESemRust(t *testing.T) {
	gateway := New(NewLegacy(0))
	motor := &fakeEngine{ids: map[string]bool{}, items: []engine.Item{
		{ID: "go-1", URL: "https://exemplo.com/x", Status: "downloading", Filename: "x.bin"},
		{ID: "go-2", URL: "https://exemplo.com/x", Status: "complete", Filename: "x.bin"},
		{ID: "go-3", URL: "   ", Status: "pending", Filename: "vazio.bin"},
	}}
	handler := gateway.knownURLs(motor)

	rec := do(handler, http.MethodPost, "/downloads/known-urls", `{"urls":["https://exemplo.com/x","https://outro.com/y"]}`)

	var parsed struct {
		Known map[string]knownEntry `json:"known"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("resposta inválida (%s): %v", rec.Body.String(), err)
	}
	entry, found := parsed.Known["https://exemplo.com/x"]
	if !found || entry.Location != "queue" || entry.Status != "Downloading" || entry.Filename != "x.bin" {
		t.Fatalf("esperava o primeiro item do motor, veio %+v (found=%v)", entry, found)
	}
	if _, found := parsed.Known["https://outro.com/y"]; found {
		t.Fatalf("URL desconhecida não devia aparecer: %s", rec.Body.String())
	}
}

func TestKnownURLsFilaDoRustVenceAFilaDoMotor(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusOK, `{"known":{"https://exemplo.com/x":{"location":"queue","status":"Complete","filename":"rust.bin"}}}`))
	motor := &fakeEngine{ids: map[string]bool{}, items: []engine.Item{
		{ID: "go-1", URL: "https://exemplo.com/x", Status: "downloading", Filename: "x.bin"},
	}}
	router := downloadsRouter(t, rust, motor)

	rec := do(router, http.MethodPost, "/downloads/known-urls", `{"urls":["https://exemplo.com/x"]}`)

	var parsed struct {
		Known map[string]knownEntry `json:"known"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("resposta inválida (%s): %v", rec.Body.String(), err)
	}
	if got := parsed.Known["https://exemplo.com/x"]; got.Location != "queue" || got.Filename != "rust.bin" {
		t.Fatalf("a fila do Rust devia prevalecer, veio %+v", got)
	}
}

func TestKnownURLsErroDoRustVoltaSemMisturarMotor(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusInternalServerError, `{"error":"quebrou"}`))
	motor := &fakeEngine{ids: map[string]bool{}, items: []engine.Item{
		{ID: "go-1", URL: "https://exemplo.com/x", Status: "downloading", Filename: "x.bin"},
	}}
	gateway := New(NewLegacy(rust.port(t)))
	handler := gateway.knownURLs(motor)

	rec := do(handler, http.MethodPost, "/downloads/known-urls", `{"urls":["https://exemplo.com/x"]}`)

	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "quebrou") {
		t.Fatalf("esperava o erro do Rust, veio %d %s", rec.Code, rec.Body.String())
	}
}

func TestDuplicadosSoORustSabeResponder(t *testing.T) {
	rust := newFakeRust(t, replyJSON(http.StatusOK, `[]`))
	motor := &fakeEngine{ids: map[string]bool{"duplicates": true}}
	router := downloadsRouter(t, rust, motor)

	do(router, http.MethodGet, "/downloads/duplicates", "")

	if len(motor.hits) != 0 || rust.callCount() != 1 {
		t.Fatalf("/downloads/duplicates não é um id: motor=%v rust=%v", motor.hits, rust.calls)
	}
}

func TestEnableEngineSemListaNaoLigaNada(t *testing.T) {
	gateway := New(NewLegacy(0))
	router := mux.NewRouter()
	if gateway.EnableEngine(router, nil, "  , ") {
		t.Fatal("lista vazia não pode ligar o motor")
	}
	if len(splitProviders("PixelDrain, Gofile ,,")) != 2 {
		t.Fatal("a lista devia ignorar espaços e itens vazios")
	}
}
