package ws

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func servidorDeTeste(t *testing.T, h *Hub) func() *websocket.Conn {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeWS(w, r, 1, 1) }))
	t.Cleanup(srv.Close)
	return func() *websocket.Conn {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}
}

func esperarClientes(t *testing.T, h *Hub, n int) {
	t.Helper()
	for fim := time.Now().Add(5 * time.Second); time.Now().Before(fim); time.Sleep(5 * time.Millisecond) {
		h.mu.Lock()
		atual := len(h.rooms[1])
		h.mu.Unlock()
		if atual == n {
			return
		}
	}
	t.Fatalf("a sala não chegou a %d clientes", n)
}

func TestBroadcastEntregaEvento(t *testing.T) {
	h := NewHub()
	conn := servidorDeTeste(t, h)()
	esperarClientes(t, h, 1)
	h.Broadcast(2, Event{Type: "outro_album"})
	h.Broadcast(1, Event{Type: "new_photo", Data: map[string]int{"id": 7}})
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if string(msg) != `{"type":"new_photo","data":{"id":7}}` {
		t.Fatalf("mensagem inesperada: %s", msg)
	}
}

func TestFecharSalaDesconecta(t *testing.T) {
	h := NewHub()
	conn := servidorDeTeste(t, h)()
	esperarClientes(t, h, 1)
	h.FecharSala(1)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNoStatusReceived) {
		t.Fatalf("esperava fechamento da conexão, veio %v", err)
	}
}

func TestMensagemGrandeDerrubaCliente(t *testing.T) {
	h := NewHub()
	conn := servidorDeTeste(t, h)()
	esperarClientes(t, h, 1)
	_ = conn.WriteMessage(websocket.TextMessage, make([]byte, maxMensagem+1))
	esperarClientes(t, h, 0)
}

// Entradas, saídas e envios simultâneos: antes, o Broadcast percorria o mapa sem
// o lock ("concurrent map iteration and map write") e podia enviar em canal fechado.
func TestBroadcastConcorrente(t *testing.T) {
	h := NewHub()
	var wg sync.WaitGroup
	fim := time.Now().Add(300 * time.Millisecond)
	for range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for time.Now().Before(fim) {
				c := &client{albumID: 1, send: make(chan []byte, 1), hub: h}
				h.register(c)
				h.unregister(c)
			}
		}()
		go func() {
			defer wg.Done()
			for time.Now().Before(fim) {
				h.Broadcast(1, Event{Type: "x"})
			}
		}()
	}
	wg.Wait()
}
