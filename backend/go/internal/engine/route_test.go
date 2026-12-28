package engine

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
)

func TestRotaTorDependeDaPorta(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.seed(Item{ID: "tor-1", Provider: "PixelDrain", Status: "pending", TorRequired: true})
	service.seed(Item{ID: "auto-1", Provider: "PixelDrain", Status: "pending", AutoTorOnLimit: true})
	service.seed(Item{ID: "auto-2", Provider: "PixelDrain", Status: "rate_limited", AutoTorOnLimit: true})

	service.mu.Lock()
	if service.routeForLocked(service.items["tor-1"]) != nil {
		t.Fatal("sem porta não pode haver rota Tor")
	}
	if service.routeForLocked(service.items["auto-1"]) != nil {
		t.Fatal("auto tor antes do limite não usa Tor")
	}
	service.torPort = 9050
	limited := service.routeForLocked(service.items["auto-2"])
	required := service.routeForLocked(service.items["tor-1"])
	service.mu.Unlock()
	if limited == nil || limited.Mode != "tor" || limited.ProxyPort != 9050 || !limited.Isolated {
		t.Fatalf("rate limit: %+v", limited)
	}
	if required == nil || required.ProxyUsername == nil || (*required.ProxyUsername)[:4] != "gdl-" {
		t.Fatalf("obrigatório: %+v", required)
	}
}

func TestDownloadTorObrigatorioPassaPeloSocks(t *testing.T) {
	payload := []byte("via-tor")
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer origin.Close()
	socks, users := listenSocks(t)
	defer socks.Close()

	service := New(openEngineDB(t), 1)
	service.SetTorPort(uint16(socks.Addr().(*net.TCPAddr).Port))
	name := "tor.bin"
	item, err := service.Add(context.Background(), AddRequest{
		URL: origin.URL + "/tor.bin", DestDir: t.TempDir(), Filename: &name, TorRequired: boolPtr(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.NetworkRoute == nil || got.NetworkRoute.Mode != "tor" {
		t.Fatalf("rota: %+v", got.NetworkRoute)
	}
	users.mu.Lock()
	defer users.mu.Unlock()
	if len(users.names) == 0 || users.names[0][:4] != "gdl-" {
		t.Fatalf("socks não viu o usuário: %+v", users.names)
	}
}

func TestSemPortaTorNaoBaixa(t *testing.T) {
	var hits int
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	defer origin.Close()
	service := New(openEngineDB(t), 1)
	name := "espera.bin"
	item, err := service.Add(context.Background(), AddRequest{
		URL: origin.URL + "/espera.bin", DestDir: t.TempDir(), Filename: &name, TorRequired: boolPtr(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := mustItem(t, service, item.ID)
	if got.Status != "pending" || got.ErrorKind == nil || *got.ErrorKind != "tor_required" {
		t.Fatalf("esperava Tor, status=%s kind=%v", got.Status, got.ErrorKind)
	}
	if hits != 0 {
		t.Fatalf("baixou sem Tor, pedidos=%d", hits)
	}
}

func boolPtr(value bool) *bool { return &value }

type sockUsers struct {
	mu    sync.Mutex
	names []string
}

func listenSocks(t *testing.T) (net.Listener, *sockUsers) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	users := &sockUsers{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveSocks(conn, users)
		}
	}()
	return ln, users
}

func serveSocks(conn net.Conn, users *sockUsers) {
	defer conn.Close()
	header := make([]byte, 2)
	if _, err := io.ReadFull(conn, header); err != nil {
		return
	}
	methods := make([]byte, int(header[1]))
	if _, err := io.ReadFull(conn, methods); err != nil {
		return
	}
	if _, err := conn.Write([]byte{0x05, 0x02}); err != nil {
		return
	}
	auth := make([]byte, 2)
	if _, err := io.ReadFull(conn, auth); err != nil {
		return
	}
	user := make([]byte, int(auth[1]))
	if _, err := io.ReadFull(conn, user); err != nil {
		return
	}
	passLen := make([]byte, 1)
	if _, err := io.ReadFull(conn, passLen); err != nil {
		return
	}
	if _, err := io.ReadFull(conn, make([]byte, int(passLen[0]))); err != nil {
		return
	}
	users.mu.Lock()
	users.names = append(users.names, string(user))
	users.mu.Unlock()
	if _, err := conn.Write([]byte{0x01, 0x00}); err != nil {
		return
	}
	req := make([]byte, 4)
	if _, err := io.ReadFull(conn, req); err != nil {
		return
	}
	var host string
	switch req[3] {
	case 0x01:
		ip := make([]byte, 4)
		if _, err := io.ReadFull(conn, ip); err != nil {
			return
		}
		host = net.IP(ip).String()
	case 0x03:
		n := make([]byte, 1)
		if _, err := io.ReadFull(conn, n); err != nil {
			return
		}
		name := make([]byte, int(n[0]))
		if _, err := io.ReadFull(conn, name); err != nil {
			return
		}
		host = string(name)
	default:
		return
	}
	portBytes := make([]byte, 2)
	if _, err := io.ReadFull(conn, portBytes); err != nil {
		return
	}
	port := int(portBytes[0])<<8 | int(portBytes[1])
	target, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer target.Close()
	if _, err := conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}
	go func() { _, _ = io.Copy(target, conn) }()
	_, _ = io.Copy(conn, target)
}

// O botão Tor do app (modo global) leva TODO download ao Tor, mesmo sem "Tor obrigatório", usando o
// host e a porta das configurações; sem eles, 127.0.0.1:9150 como no Rust. Desligado, volta ao direto.
func TestModoGlobalDoTorRotaTodoDownload(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.seed(Item{ID: "comum-1", Provider: "PixelDrain", Status: "pending"})
	route := func() *NetworkRoute {
		service.mu.Lock()
		defer service.mu.Unlock()
		return service.routeForLocked(service.items["comum-1"])
	}
	if route() != nil {
		t.Fatal("sem Tor ligado o download vai direto")
	}
	service.SetGlobalTor(true, "", 0)
	if got := route(); got == nil || got.ProxyHost != "127.0.0.1" || got.ProxyPort != 9150 || !got.Isolated {
		t.Fatalf("modo global sem endereço deveria usar 127.0.0.1:9150: %+v", got)
	}
	service.SetGlobalTor(true, "10.0.0.5", 9050)
	if got := route(); got == nil || got.ProxyHost != "10.0.0.5" || got.ProxyPort != 9050 {
		t.Fatalf("modo global deveria usar o Tor das configurações: %+v", got)
	}
	service.SetGlobalTor(false, "", 0)
	if route() != nil {
		t.Fatal("modo global desligado volta ao download direto")
	}
}

// Item com Tor obrigatório só espera enquanto não há Tor nenhum: o modo global conta como Tor.
func TestTorObrigatorioNaoEsperaComModoGlobal(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.seed(Item{ID: "obrig-1", Provider: "PixelDrain", Status: "pending", TorRequired: true})
	service.mu.Lock()
	esperaSemTor := !service.torUpLocked()
	service.mu.Unlock()
	if !esperaSemTor {
		t.Fatal("sem Tor o item obrigatório deve esperar")
	}
	service.SetGlobalTor(true, "", 0)
	service.mu.Lock()
	defer service.mu.Unlock()
	if !service.torUpLocked() {
		t.Fatal("com o modo global ligado há Tor para usar")
	}
}

// Kill switch: o Tor cai no meio do download com "Tor obrigatório". O item volta à fila esperando o
// Tor (nunca continua por outro caminho) e a conexão em andamento é derrubada.
func TestTorQueDaiMandaOItemObrigatorioDeVoltaParaAFila(t *testing.T) {
	release := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		_, _ = w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer origin.Close()
	defer close(release)
	socks, _ := listenSocks(t)
	defer socks.Close()
	service := New(openEngineDB(t), 1)
	service.SetTorPort(uint16(socks.Addr().(*net.TCPAddr).Port))
	name := "cai.bin"
	item, err := service.Add(context.Background(), AddRequest{
		URL: origin.URL + "/cai.bin", DestDir: t.TempDir(), Filename: &name, TorRequired: boolPtr(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "downloading")
	service.SetTorPort(0)
	waitStatus(t, service, item.ID, "pending")
	got := mustItem(t, service, item.ID)
	if got.ErrorKind == nil || *got.ErrorKind != "tor_required" {
		t.Fatalf("esperava tor_required, veio %v", got.ErrorKind)
	}
}
