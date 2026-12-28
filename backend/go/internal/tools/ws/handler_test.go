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

// O cliente conectado recebe o que a fila emite.
func TestBroadcastChegaAoCliente(t *testing.T) {
	conn, closeAll := dialGo(t)
	defer closeAll()
	time.Sleep(50 * time.Millisecond) // deixa o cliente se registrar no hub

	Broadcast(map[string]string{"type": "status", "id": "go-1"})

	if got := readText(t, conn); !strings.Contains(got, `"go-1"`) {
		t.Fatalf("o evento do Go devia chegar: %s", got)
	}
}
