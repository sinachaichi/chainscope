package stream

import (
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/telemetry"
)

const (
	sendBuffer  = 64
	maxRequest  = 4096
	clientPing  = 30 * time.Second
	clientAlive = 75 * time.Second
)

// methods maps client requests to a topic and the wanted state.
var methods = map[string]struct {
	topic Topic
	on    bool
}{
	"subscribeFiatRates":        {Tickers, true},
	"unsubscribeFiatRates":      {Tickers, false},
	"subscribeNewTransaction":   {Transactions, true},
	"unsubscribeNewTransaction": {Transactions, false},
	"subscribeNewBlock":         {Blocks, true},
	"unsubscribeNewBlock":       {Blocks, false},
}

// Hub tracks the clients of this process.
type Hub struct {
	mu       sync.RWMutex
	clients  map[*client]map[Feed]bool
	upgrader websocket.Upgrader
}

type client struct {
	conn *websocket.Conn
	send chan []byte
}

// NewHub accepts connections for which allow returns true.
func NewHub(allow func(*http.Request) bool) *Hub {
	return &Hub{
		clients:  map[*client]map[Feed]bool{},
		upgrader: websocket.Upgrader{CheckOrigin: allow},
	}
}

// Broadcast sends msg to the subscribers of feed. Slow clients are dropped.
func (h *Hub) Broadcast(feed Feed, msg []byte) {
	var slow []*client
	h.mu.RLock()
	for c, feeds := range h.clients {
		if !feeds[feed] {
			continue
		}
		select {
		case c.send <- msg:
		default:
			slow = append(slow, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range slow {
		h.remove(c)
	}
}

// Close disconnects every client.
func (h *Hub) Close() {
	h.mu.RLock()
	all := make([]*client, 0, len(h.clients))
	for c := range h.clients {
		all = append(all, c)
	}
	h.mu.RUnlock()
	for _, c := range all {
		h.remove(c)
	}
}

// ServeHTTP upgrades the request and serves one client.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // the upgrader already answered
	}
	c := &client{conn: conn, send: make(chan []byte, sendBuffer)}
	h.mu.Lock()
	h.clients[c] = map[Feed]bool{}
	h.mu.Unlock()
	telemetry.SocketClients.Inc()
	go c.write()
	h.read(c)
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	_, ok := h.clients[c]
	delete(h.clients, c)
	h.mu.Unlock()
	if ok {
		close(c.send)
		telemetry.SocketClients.Dec()
	}
}

func (h *Hub) read(c *client) {
	defer h.remove(c)
	c.conn.SetReadLimit(maxRequest)
	alive := func(string) error { return c.conn.SetReadDeadline(time.Now().Add(clientAlive)) }
	_ = alive("")
	c.conn.SetPongHandler(alive)
	for {
		var req struct {
			Method string `json:"method"`
			Params struct {
				Asset string `json:"asset"`
			} `json:"params"`
		}
		if err := c.conn.ReadJSON(&req); err != nil {
			return
		}
		_ = alive("")
		m, ok := methods[req.Method]
		asset, err := metric.ParseAsset(req.Params.Asset)
		if !ok || err != nil {
			continue
		}
		h.mu.Lock()
		if feeds := h.clients[c]; feeds != nil {
			feeds[Feed{asset, m.topic}] = m.on
		}
		h.mu.Unlock()
	}
}

func (c *client) write() {
	defer c.conn.Close()
	t := time.NewTicker(clientPing)
	defer t.Stop()
	for {
		kind, msg := websocket.PingMessage, []byte(nil)
		select {
		case m, ok := <-c.send:
			if !ok {
				_ = c.conn.WriteControl(websocket.CloseMessage, nil, time.Now().Add(writeWait))
				return
			}
			kind, msg = websocket.TextMessage, m
		case <-t.C:
		}
		_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
		if err := c.conn.WriteMessage(kind, msg); err != nil {
			return
		}
	}
}
