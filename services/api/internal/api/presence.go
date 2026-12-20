package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/cache"
)

const (
	posePause     = 50 * time.Millisecond // the client sends 10 poses a second, this only stops a flood
	poseHeartbeat = cache.PresenceTTL / 3
	redisRetry    = 5 * time.Second
	maxCoordinate = maxChunkPos * 16
)

type pose struct {
	Position [3]float64 `json:"position"`
	Yaw      float64    `json:"yaw"`
	Pitch    float64    `json:"pitch"`
}

func (p pose) valid() bool {
	for _, v := range append(p.Position[:], p.Yaw, p.Pitch) {
		if v < -maxCoordinate || v > maxCoordinate {
			return false
		}
	}
	return true
}

// held is a placed build that somebody is moving now. Others see it as taken. It is only a hint for
// the interface: a move with an old placement is refused anyway.
type held struct {
	Group string `json:"group"`
	// Where it stands now, both corners inclusive, so that others can mark it without asking.
	From [3]int `json:"from"`
	To   [3]int `json:"to"`
}

func (h held) valid() bool {
	if _, err := uuid.Parse(h.Group); err != nil {
		return false
	}
	for _, v := range append(h.From[:], h.To[:]...) {
		if v < -maxCoordinate || v > maxCoordinate {
			return false
		}
	}
	return true
}

// peer is one connection of a user that looks at a project. This is also the format in Redis.
type peer struct {
	ID     string `json:"id"`
	UserID int64  `json:"userId"`
	Name   string `json:"name"`
	pose
	Holding *held `json:"holding,omitempty"`
	Left    bool  `json:"left,omitempty"`
}

// presence tells others where this connection is, and this connection where others are. It only
// starts after the access to the project was checked.
type presence struct {
	cache *cache.Cache
	mapID string
	me    peer
	// Only the last pose and the last build matter, so there are no queues.
	moved chan pose
	holds chan *held

	mu sync.Mutex
	// The last news of each peer that is not sent yet. A slow client skips poses in between.
	news map[string]peer
	wake chan struct{}

	stop func()
}

func (c *chunkStream) startPresence(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	p := &presence{
		cache: c.hub.cache, mapID: c.mapID, me: peer{ID: uuid.NewString(), UserID: c.userID, Name: c.userName},
		moved: make(chan pose, 1), holds: make(chan *held, 1), news: map[string]peer{}, wake: make(chan struct{}, 1),
	}
	c.hub.watch(p)
	var running sync.WaitGroup
	running.Go(func() { p.publish(ctx) })
	running.Go(func() { p.deliver(ctx, c) })
	p.stop = func() {
		c.hub.unwatch(p)
		cancel()
		running.Wait()
	}
	c.presence = p
}

func (c *chunkStream) stopPresence() {
	if c.presence != nil {
		c.presence.stop()
		c.presence = nil
	}
}

// move is called only by the goroutine that reads the connection.
func (p *presence) move(to pose) {
	select {
	case <-p.moved:
	default:
	}
	p.moved <- to
}

// hold is called only by the goroutine that reads the connection. Nil lets the build go.
func (p *presence) hold(build *held) {
	select {
	case <-p.holds:
	default:
	}
	p.holds <- build
}

func (p *presence) publish(ctx context.Context) {
	heartbeat := time.NewTicker(poseHeartbeat)
	defer heartbeat.Stop()
	visible := false
	for {
		select {
		case <-ctx.Done():
			if visible {
				p.leave(ctx)
			}
			return
		case p.me.pose = <-p.moved:
			visible = true
		case p.me.Holding = <-p.holds:
			// Without a pose others would see the camera at zero. The build goes with the first pose.
			if !visible {
				continue
			}
		case <-heartbeat.C:
			if !visible {
				continue
			}
		}
		data, _ := json.Marshal(p.me)
		pause := posePause
		if err := p.cache.Appear(ctx, p.mapID, p.me.ID, data); err != nil && ctx.Err() == nil {
			slog.Error("presence", "err", err) // the project works without it
			pause = redisRetry
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
}

func (p *presence) leave(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	data, _ := json.Marshal(peer{ID: p.me.ID, UserID: p.me.UserID, Left: true})
	if err := p.cache.Disappear(ctx, p.mapID, p.me.ID, data); err != nil {
		slog.Error("presence", "err", err)
	}
}

// add keeps news until deliver sends them. Other tabs of the same user are not shown.
func (p *presence) add(news peer, replace bool) {
	if news.UserID == p.me.UserID {
		return
	}
	p.mu.Lock()
	if _, exists := p.news[news.ID]; replace || !exists {
		p.news[news.ID] = news
	}
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *presence) deliver(ctx context.Context, c *chunkStream) {
	// Already subscribed, so news that came in the meantime are fresher than this list.
	online, err := p.cache.Online(ctx, p.mapID)
	if err != nil && ctx.Err() == nil {
		slog.Error("presence", "err", err)
	}
	for _, data := range online {
		var other peer
		if json.Unmarshal([]byte(data), &other) == nil {
			p.add(other, false)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.wake:
		}
		p.mu.Lock()
		peers := make([]peer, 0, len(p.news))
		for _, news := range p.news {
			peers = append(peers, news)
		}
		clear(p.news)
		p.mu.Unlock()
		if len(peers) == 0 {
			continue
		}
		data, _ := json.Marshal(map[string]any{"type": "peers", "peers": peers})
		// The context of the connection: cancelling a write would close it.
		if c.write(c.ctx, websocket.MessageText, data) != nil {
			return
		}
	}
}

func (h *hub) watch(p *presence) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.presence[p.mapID] == nil {
		h.presence[p.mapID] = map[*presence]bool{}
	}
	h.presence[p.mapID][p] = true
}

func (h *hub) unwatch(p *presence) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.presence[p.mapID], p)
	if len(h.presence[p.mapID]) == 0 {
		delete(h.presence, p.mapID)
	}
}

func (h *hub) peerChanged(mapID string, data []byte) {
	var news peer
	if err := json.Unmarshal(data, &news); err != nil {
		slog.Error("presence", "err", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for p := range h.presence[mapID] {
		p.add(news, true)
	}
}
