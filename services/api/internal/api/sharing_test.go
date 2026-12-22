package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
	"github.com/evyz/litematic-ai/services/api/internal/store"
)

// Three users: the owner of a project, its editor and a stranger.
func TestSharingPostgres(t *testing.T) {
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

	type person struct {
		token string
		id    int64
	}
	join := func(name string) person {
		token, err := s.CreateSession(ctx, uuid.NewString(), name, "")
		must(err)
		session, err := s.SessionByToken(ctx, token)
		must(err)
		_, err = db.Exec("update users set balance = 100000 where id = $1", session.UserID)
		must(err)
		return person{token, session.UserID}
	}
	owner, editor, stranger := join("owner"), join("editor"), join("stranger")

	call := func(who person, method, path, body string, want int, out any) {
		t.Helper()
		r := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+who.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		if out != nil {
			must(json.Unmarshal(w.Body.Bytes(), out))
		}
	}

	var project string
	must(db.QueryRow(`insert into maps (user_id, name, data_version, palette)
		values ($1, 'castle', 1, '["minecraft:air"]') returning id`, owner.id).Scan(&project))
	path := "/maps/" + project
	fill := func(x int, block string) string {
		return fmt.Sprintf(`{"type":"fill","from":[%d,0,0],"to":[%d,0,0],"block":%q}`, x, x, block)
	}

	// Before the invitation the project does not exist for others.
	call(owner, "POST", path+"/edits", fill(0, "stone"), 200, nil)
	var chat struct{ ID string }
	call(owner, "POST", path+"/chats", `{"prompt":"tree"}`, 201, &chat)
	var request string
	must(db.QueryRow("select id from generations").Scan(&request))
	closed := []struct{ method, path, body string }{
		{"GET", path, ""}, {"GET", path + "/blocks", ""}, {"GET", path + "/edits", ""},
		{"POST", path + "/edits", fill(0, "dirt")}, {"POST", path + "/edits/goto", `{"number":0,"revision":1}`},
		{"GET", path + "/versions", ""}, {"POST", path + "/versions", ""}, {"GET", path + "/versions/1/file", ""},
		{"GET", path + "/chats", ""}, {"POST", path + "/chats", `{"prompt":"tree"}`},
		{"GET", "/chats/" + chat.ID, ""}, {"POST", "/chats/" + chat.ID + "/generations", `{"prompt":"tree"}`},
		{"GET", "/generations/" + request + "/blocks", ""}, {"POST", "/generations/" + request + "/cancel", ""},
		{"POST", path + "/place", fmt.Sprintf(`{"generation":%q,"at":[0,0,0]}`, request)},
	}
	for _, who := range []person{editor, stranger} {
		for _, c := range closed {
			call(who, c.method, c.path, c.body, 404, nil)
		}
	}
	_, err := db.Exec("insert into map_members (map_id, user_id) values ($1, $2)", project, editor.id)
	must(err)
	for _, c := range closed {
		call(stranger, c.method, c.path, c.body, 404, nil)
	}

	// The editor sees whose project it is.
	var maps []struct {
		Owner string
		Mine  bool
	}
	call(editor, "GET", "/maps", "", 200, &maps)
	if len(maps) != 1 || maps[0].Owner != "owner" || maps[0].Mine {
		t.Fatalf("editor's projects: %+v", maps)
	}
	call(owner, "GET", "/maps", "", 200, &maps)
	if len(maps) != 1 || !maps[0].Mine {
		t.Fatalf("owner's projects: %+v", maps)
	}

	// Others read a chat, but cannot write to it or cancel its requests.
	call(editor, "GET", "/chats/"+chat.ID, "", 200, nil)
	call(editor, "POST", "/generations/"+request+"/cancel", "", 404, nil)
	must(finish(ctx, s, request))
	call(editor, "POST", "/chats/"+chat.ID+"/generations", `{"prompt":"taller"}`, 403, nil)
	call(editor, "GET", "/generations/"+request+"/blocks", "", 200, nil)
	call(editor, "POST", path+"/place", fmt.Sprintf(`{"generation":%q,"at":[20,0,20]}`, request), 200, nil)

	// Who asks pays, not the owner of the project.
	balance := func(who person) int64 {
		t.Helper()
		w, err := s.Wallet(ctx, who.id)
		must(err)
		if w.Reserved != 0 {
			t.Fatalf("still reserved: %d", w.Reserved)
		}
		return w.Balance
	}
	before := balance(owner)
	call(editor, "POST", path+"/chats", `{"prompt":"house"}`, 201, &chat)
	var jobs struct{ Jobs []store.Job }
	call(owner, "GET", "/queue", "", 200, &jobs)
	if len(jobs.Jobs) != 0 {
		t.Fatalf("the owner sees a request of the editor: %+v", jobs.Jobs)
	}
	must(db.QueryRow("select id from generations where chat_id = $1", chat.ID).Scan(&request))
	must(finish(ctx, s, request))
	if balance(owner) != before || balance(editor) != 100000-30 {
		t.Fatalf("owner %d -> %d, editor %d", before, balance(owner), balance(editor))
	}
	w, err := s.Wallet(ctx, editor.id)
	must(err)
	if len(w.Entries) != 1 || w.Entries[0].Project != "castle" {
		t.Fatalf("editor's wallet: %+v", w.Entries)
	}

	// Own chats go first, whoever was the last to write.
	for _, who := range []person{owner, editor} {
		var chats []struct {
			Author string
			Mine   bool
		}
		call(who, "GET", path+"/chats", "", 200, &chats)
		if len(chats) != 2 || !chats[0].Mine || chats[1].Mine || chats[0].Author == chats[1].Author {
			t.Fatalf("chats: %+v", chats)
		}
	}

	// A removed editor loses access, but their request is still settled from their wallet.
	call(editor, "POST", "/chats/"+chat.ID+"/generations", `{"prompt":"taller"}`, 204, nil)
	_, err = db.Exec("delete from map_members")
	must(err)
	call(editor, "GET", path, "", 404, nil)
	call(editor, "GET", "/queue", "", 200, &jobs)
	call(editor, "POST", "/generations/"+jobs.Jobs[0].ID+"/cancel", "", 204, nil)
	if balance(editor) != 100000-30 {
		t.Fatal("the reservation was not released")
	}
	_, err = db.Exec("insert into map_members (map_id, user_id) values ($1, $2)", project, editor.id)
	must(err)

	testUndo(t, call, owner, editor, path, fill)

	// Both edit the same section and start chats at the same time. Nothing is lost and nothing deadlocks.
	var start int
	must(db.QueryRow("select edit_number from maps").Scan(&start))
	var wg sync.WaitGroup
	const edits = 40
	for i, who := range []person{owner, editor} {
		wg.Go(func() {
			for n := range edits {
				change := fill(i, []string{"stone", "dirt"}[n%2])
				r := httptest.NewRequest("POST", "/api"+path+"/edits", strings.NewReader(change))
				r.Header.Set("Authorization", "Bearer "+who.token)
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				if w.Code != 200 {
					t.Errorf("edit: %d %s", w.Code, w.Body)
				}
			}
		})
		wg.Go(func() {
			for range edits {
				chat, err := s.StartChat(ctx, who.id, project, "tree")
				if err != nil {
					t.Errorf("chat: %v", err)
					return
				}
				var id string
				if err := db.QueryRow("select id from generations where chat_id = $1", chat.ID).Scan(&id); err != nil {
					t.Error(err)
					return
				}
				if _, err := s.Cancel(ctx, who.id, id); err != nil {
					t.Errorf("cancel: %v", err)
				}
			}
		})
	}
	wg.Wait()
	var end, rows int
	must(db.QueryRow("select edit_number from maps").Scan(&end))
	must(db.QueryRow("select count(*) from map_edits where number > $1", start).Scan(&rows))
	if end != start+rows || rows < 2*edits-2 {
		t.Fatalf("edits from %d to %d, %d rows", start, end, rows)
	}
	balance(owner)
	balance(editor)
	var blocks []struct {
		Name  string
		Count int
	}
	call(owner, "GET", path+"/blocks", "", 200, &blocks)
	counts := map[string]int{}
	for _, b := range blocks {
		counts[b.Name] = b.Count
	}
	if counts["minecraft:dirt"] < 2 {
		t.Fatalf("one of the last edits is lost: %v", counts)
	}
}

type caller[P any] = func(who P, method, path, body string, want int, out any)

// testUndo checks that an undo takes back exactly what the user has seen in the history.
func testUndo[P any](t *testing.T, call caller[P], owner, editor P, path string, fill func(int, string) string) {
	t.Helper()
	type history struct {
		Current  int
		Revision int64
		Edits    []struct {
			Author string
			Mine   bool
		}
	}
	look := func(who P) (h history) {
		t.Helper()
		call(who, "GET", path+"/edits", "", 200, &h)
		return h
	}
	undo := func(who P, seen history, want int) {
		t.Helper()
		call(who, "POST", path+"/edits/goto", fmt.Sprintf(`{"number":%d,"revision":%d}`, seen.Current-1, seen.Revision), want, nil)
	}
	call(owner, "POST", path+"/edits", fill(5, "stone"), 200, nil)
	seen := look(owner)
	call(editor, "POST", path+"/edits", fill(6, "stone"), 200, nil)
	undo(owner, seen, 409)
	for i, who := range []P{owner, editor} {
		edits := look(who).Edits
		if edits[0].Author != "editor" || edits[1].Author != "owner" || edits[0].Mine != (i == 1) || edits[1].Mine != (i == 0) {
			t.Fatalf("authors: %+v", edits[:2])
		}
	}

	// The same number, but another edit: only the revision shows the difference.
	seen = look(owner)
	undo(editor, look(editor), 200)
	call(editor, "POST", path+"/edits", fill(7, "dirt"), 200, nil)
	if now := look(owner); now.Current != seen.Current || now.Revision == seen.Revision {
		t.Fatalf("seen %+v, now %+v", seen, now)
	}
	undo(owner, seen, 409)
	undo(owner, look(owner), 200)
}

// finish answers the next request in the queue like a worker would.
func finish(ctx context.Context, s *store.Store, want string) error {
	var task store.Task
	if _, err := s.StartNext(ctx, 1, func(next store.Task) error { task = next; return nil }); err != nil {
		return err
	}
	if task.ID != want {
		return fmt.Errorf("started %q, want %q", task.ID, want)
	}
	plan := `{"name":"Cube","parts":[{"type":"box","from":[0,0,0],"to":[2,2,2],"block":"stone"}]}`
	log := `[{"seconds":1.5,"inputTokens":20,"outputTokens":10,"problem":""}]`
	return s.Finish(ctx, store.Result{
		ID: task.ID, Plan: json.RawMessage(plan), InputTokens: 20, OutputTokens: 10, Log: json.RawMessage(log),
	})
}
