// Package hub manages WebSocket connections and routes NATS events to subscribed clients.
package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	natsgo "github.com/nats-io/nats.go"
	"github.com/oklog/ulid/v2"

	"github.com/twopointo/server/internal/event"
)

const (
	writeWait           = 10 * time.Second
	pongWait            = 60 * time.Second
	pingPeriod          = (pongWait * 9) / 10
	maxMessageSize      = 4096
	sendBufSize         = 256
	heartbeatIntervalMS = 30000
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	// TODO: restrict CheckOrigin in production (match configured domain).
	CheckOrigin: func(r *http.Request) bool { return true },
}

// Hub manages all active WebSocket connections and routes NATS events to subscribers.
type Hub struct {
	mu         sync.RWMutex
	conns      map[string]*conn               // connID → conn
	chanSubs   map[string]map[string]struct{} // channelID → set of connIDs
	serverSubs map[string]map[string]struct{} // serverID  → set of connIDs

	nc     *natsgo.Conn
	js     natsgo.JetStreamContext
	db     *pgxpool.Pool
	logger *slog.Logger
}

// conn represents a single authenticated WebSocket client.
type conn struct {
	id       string
	userID   string
	ws       *websocket.Conn
	send     chan []byte
	hub      *Hub
	once     sync.Once

	// channels and servers are written only from the readPump goroutine.
	channels map[string]struct{}
	servers  map[string]struct{}
}

// New creates a Hub ready to Run.
func New(nc *natsgo.Conn, js natsgo.JetStreamContext, db *pgxpool.Pool, logger *slog.Logger) *Hub {
	return &Hub{
		conns:      make(map[string]*conn),
		chanSubs:   make(map[string]map[string]struct{}),
		serverSubs: make(map[string]map[string]struct{}),
		nc:         nc,
		js:         js,
		db:         db,
		logger:     logger,
	}
}

// Run subscribes to NATS and routes events until ctx is cancelled.
func (h *Hub) Run(ctx context.Context) error {
	sub, err := h.nc.Subscribe("events.>", func(msg *natsgo.Msg) {
		var p event.NATSPayload
		if err := json.Unmarshal(msg.Data, &p); err != nil {
			h.logger.Debug("NATS payload parse error", "error", err)
			return
		}
		h.broadcast(p.ChannelID, p.ServerID, p.Envelope)
	})
	if err != nil {
		return fmt.Errorf("nats subscribe events.>: %w", err)
	}
	defer sub.Unsubscribe() //nolint:errcheck

	h.logger.Info("realtime hub running")
	<-ctx.Done()
	return nil
}

// HandleConn upgrades the HTTP connection to WebSocket and handles it until close.
// Blocks until the connection is closed.
func (h *Hub) HandleConn(w http.ResponseWriter, r *http.Request, userID string) {
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Debug("WS upgrade failed", "error", err)
		return
	}

	c := &conn{
		id:       ulid.Make().String(),
		userID:   userID,
		ws:       ws,
		send:     make(chan []byte, sendBufSize),
		hub:      h,
		channels: make(map[string]struct{}),
		servers:  make(map[string]struct{}),
	}

	h.addConn(c)
	defer h.removeConn(c)

	// Send HELLO with heartbeat interval.
	hello, _ := json.Marshal(event.Envelope{
		Op: event.OpHello,
		D:  json.RawMessage(`{"heartbeat_interval":` + strconv.Itoa(heartbeatIntervalMS) + `}`),
	})
	c.send <- hello

	go c.writePump()
	c.readPump() // blocks until WS close
}

func (h *Hub) addConn(c *conn) {
	h.mu.Lock()
	h.conns[c.id] = c
	h.mu.Unlock()
	h.logger.Debug("WS client connected", "conn_id", c.id, "user_id", c.userID)
}

func (h *Hub) removeConn(c *conn) {
	h.mu.Lock()
	if _, ok := h.conns[c.id]; !ok {
		h.mu.Unlock()
		return
	}
	delete(h.conns, c.id)

	for chID := range c.channels {
		if s := h.chanSubs[chID]; s != nil {
			delete(s, c.id)
		}
	}
	servers := make([]string, 0, len(c.servers))
	for srvID := range c.servers {
		if s := h.serverSubs[srvID]; s != nil {
			delete(s, c.id)
		}
		servers = append(servers, srvID)
	}
	h.mu.Unlock()

	c.once.Do(func() { close(c.send) })

	// Emit PRESENCE_UPDATE(offline) for every subscribed server.
	for _, srvID := range servers {
		h.publishPresence(c.userID, srvID, "offline")
	}
	h.logger.Debug("WS client disconnected", "conn_id", c.id, "user_id", c.userID)
}

// subscribe validates server membership and registers the conn for channel events.
// Must be called only from the conn's readPump goroutine.
func (h *Hub) subscribe(ctx context.Context, c *conn, serverID string, channelIDs []string) error {
	// Verify server membership.
	var dummy int
	err := h.db.QueryRow(ctx,
		`SELECT 1 FROM server_members WHERE server_id=$1 AND user_id=$2`,
		serverID, c.userID,
	).Scan(&dummy)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("not a member of this server")
	}
	if err != nil {
		return fmt.Errorf("membership check: %w", err)
	}

	// Filter to channels that actually belong to this server.
	rows, err := h.db.Query(ctx,
		`SELECT id FROM channels WHERE id = ANY($1) AND server_id=$2`,
		channelIDs, serverID,
	)
	if err != nil {
		return fmt.Errorf("channel lookup: %w", err)
	}
	defer rows.Close()

	var validChannels []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr == nil {
			validChannels = append(validChannels, id)
		}
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return fmt.Errorf("channel scan: %w", rowsErr)
	}

	// Update subscription maps.
	h.mu.Lock()
	if h.serverSubs[serverID] == nil {
		h.serverSubs[serverID] = make(map[string]struct{})
	}
	h.serverSubs[serverID][c.id] = struct{}{}
	c.servers[serverID] = struct{}{}

	for _, chID := range validChannels {
		if h.chanSubs[chID] == nil {
			h.chanSubs[chID] = make(map[string]struct{})
		}
		h.chanSubs[chID][c.id] = struct{}{}
		c.channels[chID] = struct{}{}
	}
	h.mu.Unlock()

	h.publishPresence(c.userID, serverID, "online")
	h.logger.Debug("WS subscribed",
		"conn_id", c.id, "user_id", c.userID,
		"server_id", serverID, "channels", len(validChannels))
	return nil
}

// broadcast delivers data to all conns subscribed to channelID (or serverID for presence).
func (h *Hub) broadcast(channelID, serverID string, data json.RawMessage) {
	if len(data) == 0 {
		return
	}
	b := []byte(data)

	h.mu.RLock()
	var targets map[string]struct{}
	if channelID != "" {
		targets = h.chanSubs[channelID]
	} else if serverID != "" {
		targets = h.serverSubs[serverID]
	}
	for connID := range targets {
		c := h.conns[connID]
		if c == nil {
			continue
		}
		select {
		case c.send <- b:
		default:
			h.logger.Warn("slow WS client, dropping message", "conn_id", connID)
		}
	}
	h.mu.RUnlock()
}

func (h *Hub) publishPresence(userID, serverID, status string) {
	payload, err := json.Marshal(event.NATSPayload{
		ServerID: serverID,
		Envelope: event.MustJSON(event.Envelope{
			Op: event.OpEvent,
			T:  event.EvtPresenceUpdate,
			D: event.MustJSON(event.PresenceUpdateData{
				UserID:   userID,
				ServerID: serverID,
				Status:   status,
			}),
		}),
	})
	if err != nil {
		return
	}
	h.js.PublishAsync(event.SubjPresenceUpdate, payload) //nolint:errcheck
}

// readPump reads from the WS and dispatches opcodes until the connection closes.
func (c *conn) readPump() {
	defer c.ws.Close()

	c.ws.SetReadLimit(maxMessageSize)
	c.ws.SetReadDeadline(time.Now().Add(pongWait))   //nolint:errcheck
	c.ws.SetPongHandler(func(string) error {
		return c.ws.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		_, raw, err := c.ws.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				c.hub.logger.Debug("WS unexpected close", "conn_id", c.id, "error", err)
			}
			return
		}

		var env event.Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}

		switch env.Op {
		case event.OpHeartbeat:
			ack, _ := json.Marshal(event.Envelope{Op: event.OpHeartbeatAck})
			select {
			case c.send <- ack:
			default:
			}

		case event.OpSubscribe:
			var req struct {
				ServerID   string   `json:"server_id"`
				ChannelIDs []string `json:"channel_ids"`
			}
			if len(env.D) == 0 || json.Unmarshal(env.D, &req) != nil || req.ServerID == "" {
				c.hub.logger.Debug("invalid SUBSCRIBE frame", "conn_id", c.id)
				continue
			}
			if err := c.hub.subscribe(context.Background(), c, req.ServerID, req.ChannelIDs); err != nil {
				c.hub.logger.Debug("SUBSCRIBE denied", "conn_id", c.id, "error", err)
			}
		}
	}
}

// writePump drains the send channel and writes to the WS.
func (c *conn) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.ws.Close()
	}()

	for {
		select {
		case msg, ok := <-c.send:
			c.ws.SetWriteDeadline(time.Now().Add(writeWait)) //nolint:errcheck
			if !ok {
				c.ws.WriteMessage(websocket.CloseMessage, []byte{}) //nolint:errcheck
				return
			}
			if err := c.ws.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}

		case <-ticker.C:
			c.ws.SetWriteDeadline(time.Now().Add(writeWait)) //nolint:errcheck
			if err := c.ws.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
