package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

// Two people fill, undo and redo in the same sections at once, and both watch the map. In the end
// both have to see what is in the database, and the history has to lead there too.
func TestCollaborationPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, db := testStore(t, ctx)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(New(ctx, s, queue.New(s, ""), keycloak.New("", ""), noRedis(t)))
	defer server.Close()
	tokens := make([]string, 2)
	for i := range tokens {
		token, err := s.CreateSession(ctx, uuid.NewString(), fmt.Sprintf("user%d", i), "")
		must(err)
		tokens[i] = token
	}
	var project string
	must(db.QueryRow(`insert into maps (user_id, name, data_version, palette)
		select id, 'castle', 1, '["minecraft:air"]' from users where name = 'user0' returning id`).Scan(&project))
	_, err := db.Exec("insert into map_members select $1, id from users where name = 'user1'", project)
	must(err)

	call := func(token, method, path, body string, out any) (int, error) {
		r, err := http.NewRequestWithContext(ctx, method, server.URL+"/api/maps/"+project+path, strings.NewReader(body))
		if err != nil {
			return 0, err
		}
		r.Header.Set("Authorization", "Bearer "+token)
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			return 0, err
		}
		defer response.Body.Close()
		if out != nil && response.StatusCode == 200 {
			return 200, json.NewDecoder(response.Body).Decode(out)
		}
		return response.StatusCode, nil
	}
	type history struct {
		Current  int
		Revision int64
		Edits    []struct{ Number int }
	}
	goTo := func(token string, number int, revision int64) (int, error) {
		return call(token, "POST", "/edits/goto", fmt.Sprintf(`{"number":%d,"revision":%d}`, number, revision), nil)
	}

	// A browser without pictures: it keeps the last state of every section.
	type viewer struct {
		sync.Mutex
		sections map[world.ChunkPos][]byte
	}
	viewers := []*viewer{{sections: map[world.ChunkPos][]byte{}}, {sections: map[world.ChunkPos][]byte{}}}
	for i, v := range viewers {
		conn, _, err := websocket.Dial(ctx, "ws"+server.URL[4:]+"/ws", nil)
		must(err)
		defer conn.CloseNow()
		conn.SetReadLimit(1 << 20)
		must(conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth","token":"`+tokens[i]+`"}`)))
		must(conn.Write(ctx, websocket.MessageText, []byte(`{"type":"camera.chunk","mapId":"`+project+`","radius":1}`)))
		go func() {
			for {
				typ, data, err := conn.Read(ctx)
				if err != nil {
					return
				}
				if typ != websocket.MessageBinary {
					continue
				}
				at := func(offset int) int { return int(int32(binary.LittleEndian.Uint32(data[offset:]))) }
				v.Lock()
				v.sections[world.ChunkPos{CX: at(2), CY: at(6), CZ: at(10)}] = data[14:]
				v.Unlock()
			}
		}()
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	done, refused := 0, 0
	for i, token := range tokens {
		wg.Go(func() {
			random := rand.New(rand.NewPCG(1, uint64(i)))
			for range 60 {
				var status int
				var err error
				if random.IntN(3) == 0 {
					var h history
					if _, err = call(token, "GET", "/edits", "", &h); err == nil {
						number := max(0, h.Current-1-random.IntN(3))
						if random.IntN(2) == 0 && len(h.Edits) > 0 {
							number = min(h.Edits[0].Number, h.Current+1)
						}
						status, err = goTo(token, number, h.Revision)
					}
				} else {
					// The area crosses a border between sections, and areas of both people overlap.
					x, block := random.IntN(20), []string{"stone", "dirt", "air", "oak_planks"}[random.IntN(4)]
					body := fmt.Sprintf(`{"type":"fill","from":[%d,0,0],"to":[%d,3,3],"block":%q}`, x, x+random.IntN(8), block)
					status, err = call(token, "POST", "/edits", body, nil)
				}
				mu.Lock()
				switch {
				case err != nil || status != 200 && status != 409:
					t.Errorf("status %d, error %v", status, err)
				case status == 409:
					refused++
				default:
					done++
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	t.Logf("%d done, %d undos refused because the other one was faster", done, refused)

	saved := func() map[world.ChunkPos][]byte {
		t.Helper()
		rows, err := db.Query("select cx, cy, cz, data from map_chunks")
		must(err)
		defer rows.Close()
		sections := map[world.ChunkPos][]byte{}
		for rows.Next() {
			var pos world.ChunkPos
			var data []byte
			must(rows.Scan(&pos.CX, &pos.CY, &pos.CZ, &data))
			sections[pos] = data
		}
		must(rows.Err())
		return sections
	}
	empty := make([]byte, 8192)
	same := func(a, b map[world.ChunkPos][]byte) bool {
		for _, pair := range [][2]map[world.ChunkPos][]byte{{a, b}, {b, a}} {
			for pos, data := range pair[0] {
				other := pair[1][pos]
				if other == nil {
					other = empty
				}
				if !bytes.Equal(data, other) {
					return false
				}
			}
		}
		return true
	}
	everyoneSees := func(want map[world.ChunkPos][]byte) {
		t.Helper()
		for i, v := range viewers {
			for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
				v.Lock()
				ok := same(v.sections, want)
				v.Unlock()
				if ok {
					break
				}
				if time.Since(start) > 5*time.Second {
					t.Fatalf("user%d sees something else than what is saved", i)
				}
			}
		}
	}
	// Something has to be on the map, otherwise the comparison proves nothing.
	if _, err := call(tokens[0], "POST", "/edits", `{"type":"fill","from":[2,0,2],"to":[18,1,2],"block":"stone"}`, nil); err != nil {
		t.Fatal(err)
	}
	final := saved()
	if len(final) != 2 {
		t.Fatalf("%d sections", len(final))
	}
	everyoneSees(final)

	// Undo everything and redo it: the history holds together.
	var h history
	_, err = call(tokens[0], "GET", "/edits", "", &h)
	must(err)
	if status, err := goTo(tokens[0], 0, h.Revision); status != 200 {
		t.Fatal(status, err)
	}
	if left := saved(); len(left) != 0 {
		t.Fatalf("%d sections after undoing everything", len(left))
	}
	everyoneSees(nil)
	if status, err := goTo(tokens[1], h.Current, h.Revision+1); status != 200 {
		t.Fatal(status, err)
	}
	if !same(saved(), final) {
		t.Fatal("redo leads to another build")
	}
	everyoneSees(final)
}
