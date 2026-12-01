package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/ws"
)

// Stream limits.
const (
	streamBuffer      = 1024 // queued messages per connection before it is dropped as too slow
	maxSubscriptions  = 200
	pingEvery         = 30 * time.Second
	streamIdleTimeout = 90 * time.Second
)

// client is one WebSocket connection; it implements marketdata.Sub.
type client struct {
	conn    *ws.Conn
	send    chan []byte
	dropped chan string
	once    sync.Once
}

func (c *client) Send(msg []byte) bool {
	select {
	case c.send <- msg:
		return true
	default:
		return false
	}
}

func (c *client) Drop(reason string) {
	c.once.Do(func() { c.dropped <- reason })
}

func (c *client) writer(done <-chan struct{}) {
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for {
		select {
		case msg := <-c.send:
			if err := c.conn.WriteMessage(ws.OpText, msg); err != nil {
				c.conn.Close()
				return
			}
		case <-t.C:
			if err := c.conn.Ping(nil); err != nil {
				c.conn.Close()
				return
			}
		case reason := <-c.dropped:
			_ = c.conn.WriteClose(ws.ClosePolicy, reason)
			c.conn.Close()
			return
		case <-done:
			return
		}
	}
}

type streamOp struct {
	Op       string   `json:"op"` // auth | subscribe | unsubscribe | ping
	Token    string   `json:"token,omitempty"`
	Channels []string `json:"channels,omitempty"`
}

// stream serves GET /api/v1/stream (WebSocket). Protocol: JSON ops from the client, JSON
// marketdata.Msg from the server; see ARCHITECTURE.md §7.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	conn, err := ws.Upgrade(w, r, s.CheckOrigin)
	if err != nil {
		return
	}
	conn.IdleTimeout = streamIdleTimeout
	conn.MaxMessage = 16 << 10
	c := &client{conn: conn, send: make(chan []byte, streamBuffer), dropped: make(chan string, 1)}
	done := make(chan struct{})
	go c.writer(done)
	defer func() {
		s.Hub.RemoveAll(c)
		close(done)
		conn.Close()
	}()
	reply := func(m marketdata.Msg) {
		if !c.Send(marketdata.Encode(m)) {
			c.Drop("subscriber too slow")
		}
	}
	account := ""
	subs := map[string]bool{}
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var op streamOp
		if err := json.Unmarshal(data, &op); err != nil {
			reply(marketdata.Msg{Type: "error", Error: "invalid JSON"})
			continue
		}
		switch op.Op {
		case "ping":
			reply(marketdata.Msg{Type: "pong"})
		case "auth":
			cl, err := s.Signer.Verify(op.Token)
			if err != nil {
				reply(marketdata.Msg{Type: "error", Error: "auth: " + err.Error()})
				continue
			}
			if account != "" && account != cl.Sub {
				reply(marketdata.Msg{Type: "error", Error: "auth: connection already authenticated as another account"})
				continue
			}
			account = cl.Sub
			reply(marketdata.Msg{Type: "authenticated", Data: map[string]string{"account": cl.Sub, "role": cl.Role}})
		case "subscribe":
			for _, ch := range op.Channels {
				if subs[ch] {
					continue
				}
				if len(subs) >= maxSubscriptions {
					reply(marketdata.Msg{Type: "error", Channel: ch, Error: "too many subscriptions (max " + strconv.Itoa(maxSubscriptions) + ")"})
					continue
				}
				if err := s.Hub.Subscribe(c, ch, account); err != nil {
					reply(marketdata.Msg{Type: "error", Channel: ch, Error: err.Error()})
					continue
				}
				subs[ch] = true
			}
		case "unsubscribe":
			for _, ch := range op.Channels {
				if subs[ch] {
					s.Hub.Unsubscribe(c, ch, account)
					delete(subs, ch)
					reply(marketdata.Msg{Type: "unsubscribed", Channel: ch})
				}
			}
		default:
			reply(marketdata.Msg{Type: "error", Error: "op must be auth, subscribe, unsubscribe or ping"})
		}
	}
}

func (s *Server) trades(w http.ResponseWriter, r *http.Request) {
	sym := r.PathValue("symbol")
	if _, _, ok := s.lookup(w, sym); !ok {
		return
	}
	limit := 100
	if q := r.URL.Query().Get("limit"); q != "" {
		v, err := strconv.Atoi(q)
		if err != nil || v < 1 || v > marketdata.TapeLen {
			fail(w, http.StatusBadRequest, "limit must be an integer from 1 to "+strconv.Itoa(marketdata.TapeLen))
			return
		}
		limit = v
	}
	t, err := s.Hub.Trades(sym, limit)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	writeJSON(w, http.StatusOK, t, "")
}

func (s *Server) candles(w http.ResponseWriter, r *http.Request) {
	sym := r.PathValue("symbol")
	if _, _, ok := s.lookup(w, sym); !ok {
		return
	}
	iv := r.URL.Query().Get("interval")
	if iv == "" {
		iv = "1m"
	}
	if _, ok := marketdata.Intervals[iv]; !ok {
		fail(w, http.StatusBadRequest, "interval must be 1m, 5m, 1h or 1d")
		return
	}
	c, err := s.Hub.Candles(sym, iv)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	writeJSON(w, http.StatusOK, c, "")
}

var _ marketdata.Sub = (*client)(nil)
