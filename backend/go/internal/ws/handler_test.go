package ws

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// dialGo abre uma conexão de cliente no Handler do Go.
func dialGo(t *testing.T) (*websocket.Conn, func()) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(Handler))
	address := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(address, nil)
	if err != nil {
		server.Close()
		t.Fatalf("conectar no Go: %v", err)
	}
	return conn, func() { conn.Close(); server.Close() }
}

func readText(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ler mensagem: %v", err)
	}
	return string(data)
}

// Sem Rust no ar o cliente recebe só o que o Go emite.
func TestBroadcastChegaAoCliente(t *testing.T) {
	UpstreamURL = nil
	conn, closeAll := dialGo(t)
	defer closeAll()
	time.Sleep(50 * time.Millisecond) // deixa o cliente se registrar no hub

	Broadcast(map[string]string{"type": "status", "id": "go-1"})

	if got := readText(t, conn); !strings.Contains(got, `"go-1"`) {
		t.Fatalf("o evento do Go devia chegar: %s", got)
	}
}

// Com Rust no ar, o que o Rust emite chega ao cliente junto com o que o Go emite.
func TestEventosDoRustSaoRepassadosAoCliente(t *testing.T) {
	rustHub := make(chan *websocket.Conn, 1)
	rust := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		rustHub <- conn
	}))
	defer rust.Close()
	UpstreamURL = func() string { return "ws" + strings.TrimPrefix(rust.URL, "http") }
	defer func() { UpstreamURL = nil }()

	conn, closeAll := dialGo(t)
	defer closeAll()
	rustSide := <-rustHub
	defer rustSide.Close()
	time.Sleep(50 * time.Millisecond)

	if err := rustSide.WriteMessage(websocket.TextMessage, []byte(`{"type":"progress","id":"rust-1"}`)); err != nil {
		t.Fatal(err)
	}
	if got := readText(t, conn); !strings.Contains(got, "rust-1") {
		t.Fatalf("o evento do Rust devia ser repassado: %s", got)
	}

	Broadcast(map[string]string{"type": "status", "id": "go-2"})
	if got := readText(t, conn); !strings.Contains(got, "go-2") {
		t.Fatalf("o evento do Go devia chegar pela mesma conexão: %s", got)
	}
}

// Se a ligação com o Rust cai, o cliente é fechado para a interface reconectar.
func TestQuedaDoRustFechaOCliente(t *testing.T) {
	rustHub := make(chan *websocket.Conn, 1)
	rust := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		rustHub <- conn
	}))
	defer rust.Close()
	UpstreamURL = func() string { return "ws" + strings.TrimPrefix(rust.URL, "http") }
	defer func() { UpstreamURL = nil }()

	conn, closeAll := dialGo(t)
	defer closeAll()
	(<-rustHub).Close()

	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("o cliente devia ser fechado quando o Rust cai")
	}
}
