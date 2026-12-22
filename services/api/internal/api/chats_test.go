package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
	"github.com/evyz/litematic-ai/services/api/internal/store"
)

func TestDeleteChatPostgres(t *testing.T) {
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
	tokens, ids := map[string]string{}, map[string]int64{}
	for _, name := range []string{"owner", "editor", "stranger"} {
		token, err := s.CreateSession(ctx, uuid.NewString(), name, "")
		must(err)
		session, err := s.SessionByToken(ctx, token)
		must(err)
		_, err = db.Exec("update users set balance = 100000 where id = $1", session.UserID)
		must(err)
		tokens[name], ids[name] = token, session.UserID
	}
	call := func(who, method, path, body string, want int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+tokens[who])
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %s %s: got %d, want %d: %s", who, method, path, w.Code, want, w.Body)
		}
		return w.Body.Bytes()
	}
	var project string
	must(db.QueryRow(`insert into maps (user_id, name, data_version, palette)
		values ($1, 'castle', 1, '["minecraft:air"]') returning id`, ids["owner"]).Scan(&project))
	_, err := db.Exec("insert into map_members values ($1, $2)", project, ids["editor"])
	must(err)
	path := "/maps/" + project
	start := func(who, prompt string) (chat, request string) {
		t.Helper()
		var c struct{ ID string }
		must(json.Unmarshal(call(who, "POST", path+"/chats", `{"prompt":"`+prompt+`"}`, 201), &c))
		must(db.QueryRow("select id from generations where chat_id = $1", c.ID).Scan(&request))
		return c.ID, request
	}
	wallet := func(who string) store.Wallet {
		t.Helper()
		w, err := s.Wallet(ctx, ids[who])
		must(err)
		return w
	}
	listed := func(who string) string {
		t.Helper()
		return string(call(who, "GET", path+"/chats", "", 200))
	}

	// A paid answer, then a request that waits and one that runs.
	paid, done := start("editor", "tree")
	must(finish(ctx, s, done))
	var seconds string
	must(db.QueryRow("select log->0->>'seconds' from generations where id = $1", done).Scan(&seconds))
	if seconds != "1.5" {
		t.Errorf("log: %q", seconds)
	}
	waiting, inQueue := start("editor", "house")
	running, request := start("editor", "tower")
	_, err = db.Exec("update generations set status = 'running', started_at = now() where id = $1", request)
	must(err)
	kept, _ := start("owner", "wall")

	// Only the author rates, and only a finished answer.
	rating := "/generations/" + done + "/rating"
	call("stranger", "PUT", rating, `{"rating":1}`, 404)
	call("owner", "PUT", rating, `{"rating":1}`, 403)
	call("editor", "PUT", rating, `{"rating":2}`, 422)
	call("editor", "PUT", "/generations/"+inQueue+"/rating", `{"rating":-1}`, 409)
	call("editor", "PUT", rating, `{"rating":-1}`, 204)
	if got := string(call("owner", "GET", "/chats/"+paid, "", 200)); !strings.Contains(got, `"rating":-1`) {
		t.Fatalf("chat: %s", got)
	}
	call("editor", "PUT", rating, `{"rating":0}`, 204)
	call("editor", "PUT", rating, `{"rating":1}`, 204)
	before := wallet("editor")
	if before.Reserved == 0 {
		t.Fatal("nothing is reserved")
	}

	// Only the author deletes, not even the owner of the project.
	for _, chat := range []string{paid, waiting, running} {
		call("stranger", "DELETE", "/chats/"+chat, "", 404)
		call("owner", "DELETE", "/chats/"+chat, "", 403)
		call("editor", "DELETE", "/chats/"+chat, "", 204)
		call("editor", "DELETE", "/chats/"+chat, "", 404)
		call("owner", "GET", "/chats/"+chat, "", 404)
		call("editor", "POST", "/chats/"+chat+"/generations", `{"prompt":"taller"}`, 404)
	}
	call("editor", "DELETE", "/chats/x", "", 404)
	call("owner", "GET", "/generations/"+done+"/blocks", "", 404)
	call("editor", "POST", path+"/place", `{"generation":"`+done+`","at":[0,0,0]}`, 404)
	for _, who := range []string{"owner", "editor"} {
		if got := listed(who); strings.Contains(got, `"tree"`) || strings.Contains(got, `"house"`) || !strings.Contains(got, kept) {
			t.Fatalf("%s sees %s", who, got)
		}
	}

	// The tokens of unfinished requests go back, the paid one stays in the history.
	after := wallet("editor")
	if after.Reserved != 0 || after.Balance != before.Balance || after.Spent != 30 {
		t.Fatalf("wallet before %+v, after %+v", before, after)
	}
	if len(after.Entries) != 1 || after.Entries[0].Prompt != "tree" || after.Entries[0].Project != "castle" {
		t.Fatalf("history: %+v", after.Entries)
	}
	var queued int
	must(db.QueryRow("select count(*) from generations where status in ('queued', 'running')").Scan(&queued))
	if queued != 1 {
		t.Fatalf("%d requests are still active", queued)
	}
	// A late answer of the worker changes nothing.
	must(s.Finish(ctx, store.Result{ID: request, Plan: []byte(`{}`), InputTokens: 20, OutputTokens: 10, Log: []byte(`"bad"`)}))
	if w := wallet("editor"); w.Balance != after.Balance {
		t.Fatalf("paid for a deleted chat: %d", w.Balance)
	}
}
