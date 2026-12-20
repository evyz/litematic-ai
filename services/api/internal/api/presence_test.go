package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
)

// Two API servers share one Redis, so people on both have to see each other.
func TestPresencePostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, db := testStore(t, ctx)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	redis := testRedis(t)
	var servers []*httptest.Server
	for range 2 {
		server := httptest.NewServer(New(ctx, s, queue.New(s, ""), keycloak.New("", ""), redis))
		defer server.Close()
		servers = append(servers, server)
	}
	tokens := map[string]string{}
	for _, name := range []string{"owner", "friend", "stranger"} {
		token, err := s.CreateSession(ctx, uuid.NewString(), name, "")
		must(err)
		tokens[name] = token
	}
	var project string
	must(db.QueryRow(`insert into maps (user_id, name, data_version, palette)
		select id, 'castle', 1, '["minecraft:air"]' from users where name = 'owner' returning id`).Scan(&project))
	_, err := db.Exec("insert into map_members select $1, id from users where name = 'friend'", project)
	must(err)

	type client struct {
		send func(message string)
		next func() peer // the next news about somebody
		conn *websocket.Conn
	}
	open := func(server int, name string) client {
		t.Helper()
		conn, _, err := websocket.Dial(ctx, "ws"+servers[server].URL[4:]+"/ws", nil)
		must(err)
		t.Cleanup(func() { conn.CloseNow() })
		news := make(chan peer, 100)
		go func() {
			defer close(news)
			for {
				typ, data, err := conn.Read(ctx)
				if err != nil {
					return
				}
				var message struct{ Peers []peer }
				if typ == websocket.MessageText && json.Unmarshal(data, &message) == nil {
					for _, p := range message.Peers {
						news <- p
					}
				}
			}
		}()
		c := client{conn: conn}
		c.send = func(message string) { must(conn.Write(ctx, websocket.MessageText, []byte(message))) }
		c.next = func() peer {
			t.Helper()
			select {
			case p := <-news:
				return p
			case <-time.After(3 * time.Second):
				t.Fatalf("%s got no news", name)
				return peer{}
			}
		}
		c.send(`{"type":"auth","token":"` + tokens[name] + `"}`)
		c.send(`{"type":"camera.chunk","mapId":"` + project + `"}`)
		return c
	}
	const at = `{"type":"camera.move","position":[`

	owner := open(0, "owner")
	owner.send(at + `1,2,3],"yaw":0.5,"pitch":-0.5}`)
	time.Sleep(300 * time.Millisecond)

	// A newcomer on the other server sees who is here already.
	friend := open(1, "friend")
	seen := friend.next()
	if seen.Name != "owner" || seen.Position != [3]float64{1, 2, 3} || seen.Yaw != 0.5 || seen.Pitch != -0.5 {
		t.Fatalf("friend sees %+v", seen)
	}
	friend.send(at + `4,5,6],"yaw":0,"pitch":0}`)
	if got := owner.next(); got.Name != "friend" || got.Position[0] != 4 {
		t.Fatalf("owner sees %+v", got)
	}

	// A flood comes as a few messages, and the last pose is never lost.
	for i := range 200 {
		data, _ := json.Marshal(map[string]any{"type": "camera.move", "position": []int{i, 0, 0}})
		friend.send(string(data))
	}
	count := 1
	for owner.next().Position[0] != 199 {
		count++
	}
	if count > 50 {
		t.Fatalf("%d messages for 200 poses", count)
	}
	friend.send(at + `1e300,0,0]}`) // out of the world, ignored

	// Others see which build is being moved, and when it is let go.
	build := uuid.NewString()
	friend.send(`{"type":"hold","holding":{"group":"` + build + `","from":[1,2,3],"to":[4,5,6]}}`)
	if got := owner.next(); got.Holding == nil || got.Holding.Group != build || got.Holding.To != [3]int{4, 5, 6} || got.Position[0] != 199 {
		t.Fatalf("owner sees %+v", got)
	}
	friend.send(`{"type":"hold","holding":{"group":"not a build"}}`) // ignored
	friend.send(`{"type":"hold","holding":null}`)
	if got := owner.next(); got.Holding != nil {
		t.Fatalf("still holding: %+v", got.Holding)
	}

	// A stranger neither sees anyone nor is seen. Another tab of the owner does not see the owner.
	stranger, tab := open(0, "stranger"), open(1, "owner")
	stranger.send(at + `7,7,7]}`)
	if got := tab.next(); got.Name != "friend" || got.Position[0] != 199 {
		t.Fatalf("second tab sees %+v", got)
	}
	friend.send(at + `8,8,8]}`)
	if got := owner.next(); got.Name != "friend" || got.Position[0] != 8 {
		t.Fatalf("owner sees %+v", got)
	}

	friend.conn.CloseNow()
	if got := owner.next(); !got.Left || got.ID == "" {
		t.Fatalf("after leaving: %+v", got)
	}
	online, err := redis.Online(ctx, project)
	must(err)
	if len(online) != 1 {
		t.Fatalf("still online: %v", online)
	}
}
