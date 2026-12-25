package ws

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	// Aceita apenas conexões da própria origem ou do frontend configurado
	// (APP_URL). Requisições sem Origin (clientes não-browser) passam — a
	// autenticação por cookie/JWT continua obrigatória no handler.
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		if strings.EqualFold(u.Host, r.Host) {
			return true
		}
		if app := os.Getenv("APP_URL"); app != "" {
			if au, err := url.Parse(app); err == nil && strings.EqualFold(u.Host, au.Host) {
				return true
			}
		}
		return false
	},
}

type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

const (
	esperaEscrita = 10 * time.Second
	esperaPong    = 60 * time.Second
	// Deve ser menor que esperaPong para o cliente responder a tempo.
	intervaloPing = 50 * time.Second
	// Os clientes só recebem eventos; nada maior que um pong é esperado deles.
	maxMensagem = 512
)

type client struct {
	albumID   int64
	conn      *websocket.Conn
	usuarioID int64
	send      chan []byte
	hub       *Hub
}

// Hub guarda as conexões por álbum. O canal send de cada cliente só é escrito e
// fechado com mu bloqueado, então nunca há envio em canal fechado.
type Hub struct {
	mu    sync.Mutex
	rooms map[int64]map[*client]bool
}

func NewHub() *Hub { return &Hub{rooms: make(map[int64]map[*client]bool)} }

var global = NewHub()

func GetHub() *Hub { return global }

func (h *Hub) register(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rooms[c.albumID] == nil {
		h.rooms[c.albumID] = make(map[*client]bool)
	}
	h.rooms[c.albumID][c] = true
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.remover(c)
}

// remover exige h.mu. Fechar o canal faz o writePump encerrar a conexão.
func (h *Hub) remover(c *client) {
	room := h.rooms[c.albumID]
	if !room[c] {
		return
	}
	delete(room, c)
	close(c.send)
	if len(room) == 0 {
		delete(h.rooms, c.albumID)
	}
}

// Broadcast envia o evento a todos os clientes do álbum, sem bloquear. Quem
// está com a fila cheia é desconectado; ao reconectar, recarrega o álbum.
func (h *Hub) Broadcast(albumID int64, event Event) {
	data, err := json.Marshal(event)
	if err != nil {
		log.Println("[WS] evento inválido:", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.rooms[albumID] {
		select {
		case c.send <- data:
		default:
			h.remover(c)
		}
	}
}

// FecharSala derruba as conexões do álbum. Usada quando alguém perde o acesso:
// quem ainda pode ver reconecta e passa de novo pela autorização.
func (h *Hub) FecharSala(albumID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.rooms[albumID] {
		h.remover(c)
	}
}

// FecharUsuario derruba todas as conexões de um usuário (ex.: troca de senha).
func (h *Hub) FecharUsuario(usuarioID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, sala := range h.rooms {
		for c := range sala {
			if c.usuarioID == usuarioID {
				h.remover(c)
			}
		}
	}
}

func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request, albumID, usuarioID int64) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("[WS] upgrade error:", err)
		return
	}
	c := &client{
		albumID:   albumID,
		usuarioID: usuarioID,
		conn:      conn,
		send:      make(chan []byte, 64),
		hub:       h,
	}
	h.register(c)
	go c.writePump()
	go c.readPump()
}

func (c *client) readPump() {
	defer func() {
		c.hub.unregister(c)
		c.conn.Close()
	}()
	c.conn.SetReadLimit(maxMensagem)
	_ = c.conn.SetReadDeadline(time.Now().Add(esperaPong))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(esperaPong))
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (c *client) writePump() {
	ticker := time.NewTicker(intervaloPing)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()
	for {
		select {
		case msg, aberto := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(esperaEscrita))
			if !aberto {
				_ = c.conn.WriteMessage(websocket.CloseMessage, nil)
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(esperaEscrita))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
