package api

import (
	"context"
	"encoding/json"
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
)

func TestDeleteProjectPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, db := testStore(t, ctx)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	handler := New(ctx, s, queue.New(s, ""), keycloak.New("", ""), noRedis(t))
	server := httptest.NewServer(handler)
	defer server.Close()
	tokens, ids := map[string]string{}, map[string]int64{}
	for _, name := range []string{"owner", "editor", "invited", "stranger"} {
		token, err := s.CreateSession(ctx, uuid.NewString(), name, "")
		must(err)
		session, err := s.SessionByToken(ctx, token)
		must(err)
		tokens[name], ids[name] = token, session.UserID
	}
	_, err := db.Exec("update users set balance = 1000000")
	must(err)
	send := func(who, method, path, body string) (int, []byte) {
		r := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+tokens[who])
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code, w.Body.Bytes()
	}
	call := func(who, method, path, body string, want int) []byte {
		t.Helper()
		status, data := send(who, method, path, body)
		if status != want {
			t.Fatalf("%s: %s %s: got %d, want %d: %s", who, method, path, status, want, data)
		}
		return data
	}
	create := func() string {
		t.Helper()
		var id string
		must(db.QueryRow(`insert into maps (user_id, name, data_version, palette)
			values ($1, 'castle', 1, '["minecraft:air"]') returning id`, ids["owner"]).Scan(&id))
		_, err := db.Exec("insert into map_members values ($1, $2)", id, ids["editor"])
		must(err)
		_, err = db.Exec("insert into map_invites (map_id, user_id, expires_at) values ($1, $2, now() + interval '1 day')", id, ids["invited"])
		must(err)
		return id
	}
	const fill = `{"type":"fill","from":[0,0,0],"to":[3,0,0],"block":"stone"}`
	project, other := create(), create()
	path := "/maps/" + project
	call("owner", "POST", path+"/edits", fill, 200)
	_, err = db.Exec("insert into map_versions (map_id, number, kind, file) values ($1, 1, 'import', 'x')", project)
	must(err)
	call("owner", "POST", "/maps/"+other+"/edits", fill, 200)

	// One request of the editor is finished and paid, one is running, one of the owner waits.
	var request, chat string
	call("editor", "POST", path+"/chats", `{"prompt":"tree"}`, 201)
	must(db.QueryRow("select id, chat_id from generations").Scan(&request, &chat))
	must(finish(ctx, s, request))
	call("editor", "POST", path+"/chats", `{"prompt":"house"}`, 201)
	must(db.QueryRow("select id from generations where prompt = 'house'").Scan(&request))
	_, err = db.Exec("update generations set status = 'running', started_at = now() where id = $1", request)
	must(err)
	call("owner", "POST", path+"/chats", `{"prompt":"tower"}`, 201)

	conn, _, err := websocket.Dial(ctx, "ws"+server.URL[4:]+"/ws", nil)
	must(err)
	defer conn.CloseNow()
	must(conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth","token":"`+tokens["editor"]+`"}`)))
	must(conn.Write(ctx, websocket.MessageText, []byte(`{"type":"camera.chunk","mapId":"`+project+`"}`)))
	waitFor := func(text string) {
		t.Helper()
		for {
			_, data, err := conn.Read(ctx)
			must(err)
			if strings.Contains(string(data), text) {
				return
			}
		}
	}
	waitFor(`"palette"`)

	const rename = `{"name":" New  name "}`
	call("stranger", "PATCH", path, rename, 404)
	call("invited", "PATCH", path, rename, 404)
	call("editor", "PATCH", path, rename, 403)
	for _, name := range []string{"", "  ", strings.Repeat("я", 101)} {
		call("owner", "PATCH", path, `{"name":"`+name+`"}`, 400)
	}
	call("owner", "PATCH", path, rename, 204)
	waitFor(`"access"`)
	for who, where := range map[string]string{"owner": path, "editor": path, "invited": "/invites"} {
		if got := string(call(who, "GET", where, "", 200)); !strings.Contains(got, `"New  name"`) {
			t.Fatalf("%s sees %s", who, got)
		}
	}
	if got := string(call("owner", "GET", "/maps/"+other, "", 200)); !strings.Contains(got, `"castle"`) {
		t.Fatalf("the other project: %s", got)
	}
	call("owner", "PATCH", path, `{"name":"castle"}`, 204)

	call("stranger", "DELETE", path, "", 404)
	call("invited", "DELETE", path, "", 404)
	call("editor", "DELETE", path, "", 403)
	call("owner", "GET", path, "", 200)
	call("owner", "DELETE", path, "", 204)
	waitFor("This project was deleted")
	call("owner", "DELETE", path, "", 404)

	// It is gone for everyone, the other project is not.
	for _, who := range []string{"owner", "editor"} {
		for _, p := range []string{path, path + "/edits", path + "/chats", path + "/versions/1/file", "/chats/" + chat} {
			call(who, "GET", p, "", 404)
		}
		call(who, "POST", path+"/edits", fill, 404)
		call(who, "POST", path+"/chats", `{"prompt":"tree"}`, 404)
		call(who, "GET", "/maps/"+other, "", 200)
		if list := string(call(who, "GET", "/maps", "", 200)); strings.Contains(list, project) || !strings.Contains(list, other) {
			t.Fatalf("%s's projects: %s", who, list)
		}
	}
	call("editor", "POST", "/chats/"+chat+"/generations", `{"prompt":"taller"}`, 404)
	if invites := string(call("invited", "GET", "/invites", "", 200)); strings.Contains(invites, project) || !strings.Contains(invites, other) {
		t.Fatalf("invites: %s", invites)
	}
	for _, table := range []string{"map_chunks", "map_edits", "map_edit_chunks", "map_block_entities", "map_entities", "map_versions", "map_members", "map_invites"} {
		var rows int
		must(db.QueryRow("select count(*) from "+table+" where map_id = $1", project).Scan(&rows))
		if rows != 0 {
			t.Fatalf("%d rows left in %s", rows, table)
		}
	}

	// Reserved tokens are back, the finished request is still in the wallet with its project.
	for _, who := range []string{"owner", "editor"} {
		w, err := s.Wallet(ctx, ids[who])
		must(err)
		spent := map[string]int64{"editor": 30}[who]
		if w.Reserved != 0 || w.Balance != 1000000-spent || w.Spent != spent {
			t.Fatalf("%s's wallet: %+v", who, w)
		}
		if who == "editor" && (len(w.Entries) != 1 || w.Entries[0].Project != "castle" || w.Entries[0].Prompt != "tree") {
			t.Fatalf("editor's history: %+v", w.Entries)
		}
	}

	// Deleting while others work: no deadlock, no blocks and no requests are left behind.
	for range 15 {
		id := create()
		var wg sync.WaitGroup
		for _, who := range []string{"owner", "editor"} {
			for _, job := range [][2]string{{"/edits", fill}, {"/chats", `{"prompt":"tree"}`}} {
				wg.Go(func() {
					for range 4 {
						status, data := send(who, "POST", "/maps/"+id+job[0], job[1])
						if status >= 500 {
							t.Errorf("%s: %d %s", job[0], status, data)
						}
					}
				})
			}
		}
		wg.Go(func() {
			if status, data := send("owner", "DELETE", "/maps/"+id, ""); status != http.StatusNoContent {
				t.Errorf("delete: %d %s", status, data)
			}
		})
		wg.Wait()
		var left int
		must(db.QueryRow(`select (select count(*) from map_chunks where map_id = $1) +
			(select count(*) from map_edits where map_id = $1) + (select count(*) from generations g join chats c on c.id = g.chat_id
			where c.map_id = $1 and g.status in ('queued', 'running'))`, id).Scan(&left))
		if left != 0 {
			t.Fatalf("%d rows left", left)
		}
	}
	var queued struct{ Jobs []json.RawMessage }
	must(json.Unmarshal(call("owner", "GET", "/queue", "", 200), &queued))
	if len(queued.Jobs) != 0 {
		t.Fatalf("still in the queue: %d", len(queued.Jobs))
	}
}
