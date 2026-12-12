package gateway

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Messages sent to browsers over the stream.
type (
	snapshotMsg struct {
		Type    string       `json:"type"` // "snapshot"
		Sensors []SensorView `json:"sensors"`
		Alerts  []Alert      `json:"alerts"`
	}
	sensorsMsg struct {
		Type    string       `json:"type"` // "sensors"
		Sensors []SensorView `json:"sensors"`
	}
	alertMsg struct {
		Type  string `json:"type"` // "alert"
		Alert Alert  `json:"alert"`
	}
)

// wsClient is one browser connection. send is bounded; a client that cannot
// keep up is disconnected rather than buffered without limit.
type wsClient struct {
	ip     string
	send   chan []byte
	cancel context.CancelFunc
	once   sync.Once
	slow   atomic.Bool
}

func (c *wsClient) drop() { c.once.Do(c.cancel) }

type hub struct {
	mu      sync.Mutex
	clients map[*wsClient]struct{}
	perIP   map[string]int
	pending int // reserved slots not yet upgraded
	max     int
	maxIP   int
}

func newHub(maxClients, maxPerIP int) *hub {
	return &hub{clients: map[*wsClient]struct{}{}, perIP: map[string]int{}, max: maxClients, maxIP: maxPerIP}
}

// reserve claims a slot for ip before the WebSocket upgrade.
func (h *hub) reserve(ip string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.clients)+h.pending >= h.max || h.perIP[ip] >= h.maxIP {
		return false
	}
	h.perIP[ip]++
	h.pending++
	return true
}

// add registers c (whose slot was reserved) and queues first, atomically with
// respect to broadcasts, so c sees every event after its snapshot.
func (h *hub) add(c *wsClient, first func() []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pending--
	h.clients[c] = struct{}{}
	c.send <- first()
}

// release frees a reservation that never became a client.
func (h *hub) release(ip string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pending--
	h.decIP(ip)
}

func (h *hub) remove(c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		h.decIP(c.ip)
	}
}

func (h *hub) decIP(ip string) {
	if h.perIP[ip]--; h.perIP[ip] <= 0 {
		delete(h.perIP, ip)
	}
}

func (h *hub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// broadcast queues msg for every client and drops the ones whose queue is
// full. It returns the number dropped.
func (h *hub) broadcast(msg []byte) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	dropped := 0
	for c := range h.clients {
		select {
		case c.send <- msg:
		default:
			if c.slow.CompareAndSwap(false, true) {
				c.drop()
				dropped++
			}
		}
	}
	return dropped
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // only our own plain structs are marshalled
	}
	return b
}

// writeLoop sends queued messages and pings until ctx ends.
func writeLoop(ctx context.Context, conn *websocket.Conn, c *wsClient, writeTimeout, pingEvery time.Duration) error {
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg := <-c.send:
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := conn.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				return err
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := conn.Ping(pctx)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}
