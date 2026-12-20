package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/evyz/litematic-ai/services/api/internal/cache"
	"github.com/evyz/litematic-ai/services/api/internal/store"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

const (
	maxRadius    = 8
	writeTimeout = 15 * time.Second
	maxChunkPos  = 1 << 24
)

type clientMessage struct {
	Type   string `json:"type"`
	Token  string `json:"token"`
	MapID  string `json:"mapId"`
	CX     int    `json:"cx"`
	CZ     int    `json:"cz"`
	Radius int    `json:"radius"`
	pose
	// For hold: the build that this connection is moving, nil when it lets it go.
	Holding *held `json:"holding"`
}

type column struct{ cx, cz int }

// chunkStream is one WebSocket connection: it sends columns around the camera.
type chunkStream struct {
	store *store.Store
	hub   *hub
	conn  *websocket.Conn
	// Context of the whole connection.
	ctx      context.Context
	userID   int64
	userName string
	// Hash of the session token, see sessionEnded.
	session []byte
	mapID   string

	// Held while a column is read from the database and sent. So an edit that is committed in
	// between is sent after the old blocks, never before them.
	mu sync.Mutex
	// Columns the client has. The client unloads by the same rule, see forget.
	sent map[column]bool

	cancel context.CancelFunc
	done   chan struct{}

	// Nil until a project is open.
	presence *presence
}

// hub knows who looks at which map.
type hub struct {
	mu      sync.Mutex
	clients map[*chunkStream]context.Context
	streams map[string]map[*chunkStream]context.Context

	cache    *cache.Cache
	presence map[string]map[*presence]bool
}

func newHub(c *cache.Cache) *hub {
	return &hub{
		clients: map[*chunkStream]context.Context{}, streams: map[string]map[*chunkStream]context.Context{},
		cache: c, presence: map[string]map[*presence]bool{},
	}
}

func (h *hub) join(ctx context.Context, mapID string, c *chunkStream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.streams[mapID] == nil {
		h.streams[mapID] = map[*chunkStream]context.Context{}
	}
	h.streams[mapID][c] = ctx
}

func (h *hub) leave(mapID string, c *chunkStream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.streams[mapID], c)
	if len(h.streams[mapID]) == 0 {
		delete(h.streams, mapID)
	}
}

// mapChanged is called after an edit is committed. It does not wait for slow clients.
func (h *hub) mapChanged(mapID string, chunks []world.ChunkPos) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c, ctx := range h.streams[mapID] {
		go c.refresh(ctx, mapID, chunks)
	}
}

// accessChanged tells one user, and everyone who has the project open, to ask again for invites,
// members and the list of projects.
func (h *hub) accessChanged(mapID string, userID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c, ctx := range h.clients {
		if _, open := h.streams[mapID][c]; open || c.userID == userID {
			go c.write(ctx, websocket.MessageText, []byte(`{"type":"access"}`))
		}
	}
}

// closeProject is for people who have lost access. With userID 0 it closes the project for everyone.
func (h *hub) closeProject(mapID string, userID int64, reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c, ctx := range h.streams[mapID] {
		if userID == 0 || c.userID == userID {
			go func() {
				c.sendError(ctx, "not_found", reason)
				c.conn.Close(websocket.StatusPolicyViolation, "no access")
			}()
		}
	}
}

func (h *hub) walletChanged(id int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c, ctx := range h.clients {
		if c.userID == id {
			go c.write(ctx, websocket.MessageText, []byte(`{"type":"wallet"}`))
		}
	}
}

// sessionEnded closes the connections of a session. The client then shows the login page.
func (h *hub) sessionEnded(session store.Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c, ctx := range h.clients {
		if bytes.Equal(c.session, session.TokenHash) {
			go func() {
				c.sendError(ctx, "unauthorized", "login required")
				c.conn.Close(websocket.StatusPolicyViolation, "unauthorized")
			}()
		}
	}
}

// queueChanged only tells clients to ask for the queue again: places differ from user to user.
func (h *hub) queueChanged() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, streams := range h.streams {
		for c, ctx := range streams {
			go c.write(ctx, websocket.MessageText, []byte(`{"type":"queue"}`))
		}
	}
}

// websocket streams chunks. Browsers cannot set headers on a WebSocket, and a token in the URL
// would end up in logs, so the token comes in the first message.
func (s *server) websocket(w http.ResponseWriter, r *http.Request) {
	// Accept also rejects requests from other origins.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		CompressionMode: websocket.CompressionNoContextTakeover,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(4096)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	authCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	msg, err := readMessage(authCtx, conn)
	if err != nil {
		return
	}
	stream := &chunkStream{store: s.store, hub: s.hub, conn: conn, ctx: ctx, sent: map[column]bool{}}
	session, err := s.store.SessionByToken(ctx, msg.Token)
	if msg.Type != "auth" || errors.Is(err, store.ErrUnauthorized) {
		stream.sendError(ctx, "unauthorized", "login required")
		conn.Close(websocket.StatusPolicyViolation, "unauthorized")
		return
	}
	if err != nil {
		slog.Error("websocket auth", "err", err)
		conn.Close(websocket.StatusInternalError, "internal error")
		return
	}
	stream.userID, stream.userName, stream.session = session.UserID, session.User.Name, session.TokenHash
	s.hub.mu.Lock()
	s.hub.clients[stream] = ctx
	s.hub.mu.Unlock()
	defer func() { s.hub.mu.Lock(); delete(s.hub.clients, stream); s.hub.mu.Unlock() }()
	stream.write(ctx, websocket.MessageText, []byte(`{"type":"wallet"}`))

	for {
		msg, err := readMessage(ctx, conn)
		if err != nil {
			break
		}
		switch {
		case msg.Type == "camera.chunk":
			stream.moveTo(ctx, msg)
		case msg.Type == "camera.move" && msg.pose.valid():
			if stream.presence != nil {
				stream.presence.move(msg.pose)
			}
		case msg.Type == "hold" && (msg.Holding == nil || msg.Holding.valid()):
			if stream.presence != nil {
				stream.presence.hold(msg.Holding)
			}
		default:
			stream.sendError(ctx, "bad_request", "unknown message")
		}
	}
	cancel()
	stream.stopSending()
	stream.stopPresence()
	s.hub.leave(stream.mapID, stream)
}

func readMessage(ctx context.Context, conn *websocket.Conn) (clientMessage, error) {
	var msg clientMessage
	_, data, err := conn.Read(ctx)
	if err != nil {
		return msg, err
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		conn.Close(websocket.StatusUnsupportedData, "expected JSON")
		return msg, err
	}
	return msg, nil
}

func (c *chunkStream) stopSending() {
	if c.cancel != nil {
		c.cancel()
		<-c.done
		c.cancel = nil
	}
}

func (c *chunkStream) moveTo(ctx context.Context, msg clientMessage) {
	c.stopSending()
	if msg.Radius < 0 || msg.Radius > maxRadius || abs(msg.CX) > maxChunkPos || abs(msg.CZ) > maxChunkPos {
		c.sendError(ctx, "bad_request", "invalid chunk or radius")
		return
	}
	if msg.MapID != c.mapID {
		c.stopPresence()
		// Join first: an edit made after the palette is read must not be missed.
		c.hub.leave(c.mapID, c)
		c.setMap(msg.MapID)
		c.hub.join(ctx, msg.MapID, c)
		err := c.sendPalette(ctx)
		if err != nil {
			c.hub.leave(c.mapID, c)
			c.setMap("")
			if errors.Is(err, store.ErrNotFound) {
				c.sendError(ctx, "not_found", "project not found")
			} else {
				c.internalError(ctx, err)
			}
			return
		}
		c.startPresence(ctx)
	}
	c.forget(msg.CX, msg.CZ, msg.Radius)

	// A new camera position cancels what is still queued for the old one.
	sendCtx, cancel := context.WithCancel(ctx)
	c.cancel, c.done = cancel, make(chan struct{})
	go func() {
		defer close(c.done)
		c.send(ctx, sendCtx, columnsAround(msg.CX, msg.CZ, msg.Radius))
	}()
}

// forget drops columns the client has unloaded. One extra chunk of distance keeps columns
// from flickering when the camera walks along a chunk border.
func (c *chunkStream) forget(cx, cz, radius int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for col := range c.sent {
		if max(abs(col.cx-cx), abs(col.cz-cz)) > radius+1 {
			delete(c.sent, col)
		}
	}
}

func (c *chunkStream) send(ctx, sendCtx context.Context, columns []column) {
	for _, col := range columns {
		if sendCtx.Err() != nil {
			return
		}
		// Queries and writes use ctx: cancelling a write would close the whole connection.
		if err := c.sendColumn(ctx, col); err != nil {
			c.internalError(ctx, err)
			return
		}
	}
}

func (c *chunkStream) sendColumn(ctx context.Context, col column) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sent[col] {
		return nil
	}
	chunks, err := c.store.ColumnChunks(ctx, c.mapID, col.cx, col.cz)
	if err != nil {
		return err
	}
	for _, chunk := range chunks {
		if err := c.write(ctx, websocket.MessageBinary, chunkFrame(chunk)); err != nil {
			return err
		}
	}
	c.sent[col] = true
	return nil
}

func (c *chunkStream) setMap(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mapID = id
	clear(c.sent)
}

// sendPalette sends the whole palette. It only grows, so the client can ignore a shorter one.
func (c *chunkStream) sendPalette(ctx context.Context) error {
	m, err := c.store.Map(ctx, c.userID, c.mapID)
	if err != nil {
		return err
	}
	data, err := json.Marshal(map[string]any{"type": "palette", "palette": m.Palette})
	if err != nil {
		return err
	}
	return c.write(ctx, websocket.MessageText, data)
}

// refresh sends changed sections that the client already has. Others will come from the database
// as usual. It always reads the current state, so several edits may be refreshed in any order.
func (c *chunkStream) refresh(ctx context.Context, mapID string, changed []world.ChunkPos) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mapID != mapID {
		return
	}
	if err := c.sendPalette(ctx); err != nil {
		c.internalError(ctx, err)
		return
	}
	columns := map[column][]int{}
	for _, pos := range changed {
		if col := (column{pos.CX, pos.CZ}); c.sent[col] {
			columns[col] = append(columns[col], pos.CY)
		}
	}
	for col, sections := range columns {
		chunks, err := c.store.ColumnChunks(ctx, mapID, col.cx, col.cz)
		if err != nil {
			c.internalError(ctx, err)
			return
		}
		for _, cy := range sections {
			// Not in the database means that the edit has removed all blocks of the section.
			chunk := store.MapChunk{CX: col.cx, CY: cy, CZ: col.cz, Data: make([]byte, 8192)}
			for _, saved := range chunks {
				if saved.CY == cy {
					chunk = saved
				}
			}
			if c.write(ctx, websocket.MessageBinary, chunkFrame(chunk)) != nil {
				return
			}
		}
	}
	c.write(ctx, websocket.MessageText, []byte(`{"type":"edited"}`))
}

// columnsAround lists the square around the camera, nearest columns first.
func columnsAround(cx, cz, radius int) []column {
	var out []column
	for dx := -radius; dx <= radius; dx++ {
		for dz := -radius; dz <= radius; dz++ {
			out = append(out, column{cx + dx, cz + dz})
		}
	}
	distance := func(c column) int { return (c.cx-cx)*(c.cx-cx) + (c.cz-cz)*(c.cz-cz) }
	slices.SortStableFunc(out, func(a, b column) int { return cmp.Compare(distance(a), distance(b)) })
	return out
}

// chunkFrame: u8 type=1 | u8 version=1 | i32 cx | i32 cy | i32 cz | 4096 x u16, little-endian.
func chunkFrame(c store.MapChunk) []byte {
	frame := make([]byte, 0, 14+len(c.Data))
	frame = append(frame, 1, 1)
	for _, v := range []int{c.CX, c.CY, c.CZ} {
		frame = binary.LittleEndian.AppendUint32(frame, uint32(int32(v)))
	}
	return append(frame, c.Data...)
}

func (c *chunkStream) write(ctx context.Context, typ websocket.MessageType, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return c.conn.Write(ctx, typ, data)
}

func (c *chunkStream) sendError(ctx context.Context, code, message string) {
	data, _ := json.Marshal(map[string]string{"type": "error", "code": code, "message": message})
	c.write(ctx, websocket.MessageText, data)
}

func (c *chunkStream) internalError(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return // the client has left
	}
	slog.Error("chunk stream", "err", err)
	c.sendError(ctx, "internal", "internal error")
}

func abs(v int) int { return max(v, -v) }
