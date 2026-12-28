// Package ws entrega os eventos de download à interface pelo WebSocket /ws.
//
// A interface abre UMA conexão com o Go. Por ela chegam os eventos da fila de
// downloads (progresso, status, concluído, stats_tick...).
package ws

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// writeWait é quanto esperamos para entregar uma mensagem a um cliente.
	writeWait = 5 * time.Second
	// readWait é quanto esperamos sem ouvir o cliente antes de dar a conexão
	// por morta. Cada pong renova o prazo.
	readWait = 60 * time.Second
	// pingEvery é o intervalo dos pings que mantêm a conexão viva.
	pingEvery = 30 * time.Second
	// sendBuffer é quantas mensagens cada cliente pode ter na fila de saída.
	sendBuffer = 256
)

var upgrader = websocket.Upgrader{
	CheckOrigin:     func(r *http.Request) bool { return true },
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

// client é uma conexão da interface. Só a goroutine writePump escreve nela,
// porque a biblioteca não aceita dois escritores ao mesmo tempo.
type client struct {
	conn *websocket.Conn
	send chan []byte
	once sync.Once
	done chan struct{}
}

func newClient(conn *websocket.Conn) *client {
	return &client{conn: conn, send: make(chan []byte, sendBuffer), done: make(chan struct{})}
}

// close encerra o cliente uma única vez, de qualquer goroutine.
func (c *client) close() {
	c.once.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}

// enqueue põe uma mensagem na fila de saída sem travar quem envia.
// Cliente lento perde mensagem em vez de atrasar todos os outros.
func (c *client) enqueue(data []byte) {
	select {
	case c.send <- data:
	default:
	}
}

// writePump escreve as mensagens da fila e os pings na conexão.
func (c *client) writePump() {
	ticker := time.NewTicker(pingEvery)
	defer ticker.Stop()
	defer c.close()
	for {
		select {
		case data := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}

// hub guarda os clientes conectados e entrega a todos o que for emitido.
type hub struct {
	mu      sync.RWMutex
	clients map[*client]struct{}
}

var globalHub = &hub{clients: map[*client]struct{}{}}

func (h *hub) add(c *client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *hub) remove(c *client) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
	c.close()
}

func (h *hub) broadcast(data []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		c.enqueue(data)
	}
}

// Broadcast serializa um valor em JSON e o envia a todos os clientes.
func Broadcast(v interface{}) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	globalHub.broadcast(data)
}

// BroadcastRaw envia bytes já prontos a todos os clientes.
func BroadcastRaw(data []byte) {
	globalHub.broadcast(data)
}

// Handler atende GET /ws: abre a conexão e a mantém até o cliente sair.
func Handler(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("ws: falha no upgrade: %v", err)
		return
	}
	c := newClient(conn)
	globalHub.add(c)
	defer globalHub.remove(c)

	go c.writePump()

	// O que o cliente manda é ignorado. Só lemos para
	// detectar a desconexão e renovar o prazo quando chega um pong.
	_ = conn.SetReadDeadline(time.Now().Add(readWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(readWait))
	})
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(readWait))
	}
}
