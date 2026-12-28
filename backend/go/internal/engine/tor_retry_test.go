package engine

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/tools/reconnect"
)

// Com "Tor ao atingir o limite", o limite do host troca o circuito (usuário SOCKS novo) e tenta de
// novo em 20 s, sem esperar o mesmo IP liberar.
func TestLimiteDoHostTrocaOCircuitoTor(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.SetTorPort(9050)
	service.seed(Item{ID: "abcd1234-x", Provider: "Mega", Status: "rate_limited", AutoTorOnLimit: true, MaxRetries: 3,
		NetworkRoute: newTorRoute("abcd1234-x", "127.0.0.1", 9050, 0)})
	service.mu.Lock()
	item := service.items["abcd1234-x"]
	before := *item.NetworkRoute.ProxyUsername
	event, wait, handled := service.torRetryLocked(item)
	after := item.NetworkRoute
	status := item.Status
	service.mu.Unlock()
	_ = event
	if !handled || wait != torRetryDelay || status != "pending" {
		t.Fatalf("handled=%v espera=%v status=%s", handled, wait, status)
	}
	if *after.ProxyUsername == before || after.CircuitChanges != 1 || *after.ProxyUsername != "gdl-abcd1234-1" {
		t.Fatalf("o circuito não foi trocado: antes %s, depois %+v", before, after)
	}
}

// Quem dividia o circuito com o download limitado troca junto (o limite é do IP de saída).
func TestTrocaDeCircuitoVaiParaQuemDividiaOMesmo(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.SetTorPort(9050)
	shared := newTorRoute("aaaaaaaa-1", "127.0.0.1", 9050, 0)
	other := *shared
	service.seed(Item{ID: "aaaaaaaa-1", Provider: "Mega", Status: "rate_limited", AutoTorOnLimit: true, NetworkRoute: shared})
	service.seed(Item{ID: "bbbbbbbb-2", Provider: "Mega", Status: "downloading", NetworkRoute: &other})
	service.seed(Item{ID: "cccccccc-3", Provider: "Gofile", Status: "downloading", NetworkRoute: &other})
	service.mu.Lock()
	service.torRetryLocked(service.items["aaaaaaaa-1"])
	mine, mate, stranger := *service.items["aaaaaaaa-1"].NetworkRoute.ProxyUsername, *service.items["bbbbbbbb-2"].NetworkRoute.ProxyUsername, *service.items["cccccccc-3"].NetworkRoute.ProxyUsername
	service.mu.Unlock()
	if mine != mate || mine == stranger {
		t.Fatalf("meu=%s colega=%s outro-host=%s", mine, mate, stranger)
	}
}

// O Mega bloqueia quase toda a saída do Tor: depois de 15 trocas sem sucesso o Tor é desligado só
// neste download, que segue pela conexão direta.
func TestMegaDesligaOTorDepoisDeVariasTrocas(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.SetTorPort(9050)
	service.seed(Item{ID: "mega1234-x", Provider: "Mega", Status: "rate_limited", AutoTorOnLimit: true, TorLimitRetries: megaTorAutoDisable - 1,
		NetworkRoute: newTorRoute("mega1234-x", "127.0.0.1", 9050, 14)})
	service.mu.Lock()
	defer service.mu.Unlock()
	item := service.items["mega1234-x"]
	if _, _, handled := service.torRetryLocked(item); !handled || item.AutoTorOnLimit || item.NetworkRoute != nil {
		t.Fatalf("o Tor deveria ter sido desligado: auto=%v rota=%v", item.AutoTorOnLimit, item.NetworkRoute)
	}
}

func TestSemTorOuSemMarcaONormalSegue(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.seed(Item{ID: "a", Provider: "Mega", Status: "rate_limited", AutoTorOnLimit: true})
	service.seed(Item{ID: "b", Provider: "Mega", Status: "rate_limited"})
	service.SetTorPort(9050)
	service.mu.Lock()
	defer service.mu.Unlock()
	if _, _, handled := service.torRetryLocked(service.items["b"]); handled {
		t.Fatal("sem a marca de Tor o limite segue o fluxo normal")
	}
	service.torPort = 0
	if _, _, handled := service.torRetryLocked(service.items["a"]); handled {
		t.Fatal("sem Tor aberto não há circuito para trocar")
	}
}

// Reconexão do roteador: ao bater o limite com a opção ligada, o comando roda e, dando certo, todo
// download parado por limite volta a tentar na hora (IP novo para todos).
func TestReconexaoDoRoteadorAcordaOsLimitados(t *testing.T) {
	var calls atomic.Int32
	service := New(openEngineDB(t), 1)
	service.reconnectFunc = func(_ context.Context, cfg reconnect.Config) (bool, error) {
		calls.Add(1)
		if cfg.Method != "router_script" || cfg.Command != "reiniciar.sh {router_ip}" || cfg.RouterIP != "192.168.0.1" {
			t.Errorf("configuração: %+v", cfg)
		}
		return true, nil
	}
	settings := `{"useReconnectOnRateLimit":true,"reconnectMethod":"router_script","reconnectCommand":"reiniciar.sh {router_ip}","routerIp":"192.168.0.1"}`
	if err := db.SaveRawSettings(service.db, "public_settings", []byte(settings)); err != nil {
		t.Fatal(err)
	}
	retryAt := nowUnix() + 3600
	service.seed(Item{ID: "l1", Provider: "Rapidgator", Status: "rate_limited", RetryAt: &retryAt, URL: "http://127.0.0.1:1/x", DestPath: t.TempDir() + "/x"})
	service.maybeReconnect()
	if calls.Load() != 1 {
		t.Fatalf("o comando deveria rodar uma vez, rodou %d", calls.Load())
	}
	if got := mustItem(t, service, "l1"); got.Status == "rate_limited" || got.RetryAt != nil {
		t.Fatalf("o item continua esperando: %+v", got)
	}
}

func TestReconexaoDesligadaNaoRodaComando(t *testing.T) {
	service := New(openEngineDB(t), 1)
	called := false
	service.reconnectFunc = func(context.Context, reconnect.Config) (bool, error) { called = true; return true, nil }
	service.maybeReconnect()
	if called {
		t.Fatal("com a opção desligada o comando não roda")
	}
}

// De ponta a ponta com Tor: servidor limita, o item vira pendente com circuito novo e tenta de novo.
func TestLimiteComTorIsoladoTentaDeNovoPorOutroCircuito(t *testing.T) {
	var hits atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			return
		}
		hits.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("RATE_LIMIT:60:aguarde"))
	}))
	defer origin.Close()
	socks, users := listenSocks(t)
	defer socks.Close()
	service := New(openEngineDB(t), 1)
	service.SetTorPort(uint16(socks.Addr().(*net.TCPAddr).Port))
	auto := true
	item, err := service.Add(context.Background(), AddRequest{URL: origin.URL + "/l.bin", DestDir: t.TempDir(), AutoTorOnLimit: &auto, TorRequired: &auto})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && mustItem(t, service, item.ID).NetworkRoute == nil {
		time.Sleep(50 * time.Millisecond)
	}
	for time.Now().Before(deadline) {
		got := mustItem(t, service, item.ID)
		if got.Status == "pending" && got.NetworkRoute != nil && got.NetworkRoute.CircuitChanges >= 1 {
			users.mu.Lock()
			defer users.mu.Unlock()
			if len(users.names) == 0 {
				t.Fatal("o SOCKS não viu nenhuma conexão")
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("o circuito não foi trocado: %+v", mustItem(t, service, item.ID))
}

func TestUsuarioSocksPorArquivoDaPasta(t *testing.T) {
	base := "gdl-abcd1234-2"
	if perFileSocksUser(base, 0) != "gdl-abcd1234-2-f0" || perFileSocksUser(base, 1) == perFileSocksUser(base, 0) {
		t.Fatal("cada arquivo precisa de um usuário diferente (um circuito por arquivo)")
	}
}

// Sem rota Tor, o arquivo da pasta usa o mesmo cliente do download.
func TestArquivoDePastaSemTorUsaOMesmoCliente(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.seed(Item{ID: "p", Provider: "Gofile", Status: "downloading"})
	client := &http.Client{}
	if got := service.clientForChild("p", client, 3); got != client {
		t.Fatal("sem Tor o cliente deve ser o mesmo")
	}
}
