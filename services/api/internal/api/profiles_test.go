package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
)

// Spending is private until the owner shows it. Balance and history are never shown to others.
func TestProfilesPostgres(t *testing.T) {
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
	tokens := map[string]string{}
	for _, name := range []string{"anna", "boris"} {
		token, err := s.CreateSession(ctx, uuid.NewString(), name, "")
		must(err)
		tokens[name] = token
	}
	// One paid generation of anna.
	_, err := db.Exec(`with anna as (select id from users where name = 'anna'),
		m as (insert into maps (user_id, name, data_version, palette) select id, 'castle', 1, '["minecraft:air"]' from anna returning id),
		c as (insert into chats (map_id, title, user_id) select m.id, 'tree', anna.id from m, anna returning id),
		g as (insert into generations (chat_id, prompt, status) select id, 'tree', 'done' from c returning id)
		insert into wallet_entries (user_id, kind, tokens, balance_after, generation_id)
		select anna.id, 'generation', -1500, 0, g.id from anna, g`)
	must(err)
	call := func(who, method, path, body string, want int) map[string]any {
		t.Helper()
		r := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+tokens[who])
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s %s: got %d, want %d: %s", who, method, path, w.Code, want, w.Body)
		}
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}

	if got := call("anna", "GET", "/settings", "", http.StatusOK); got["showSpending"] != false {
		t.Fatalf("settings: %v", got)
	}
	got := call("boris", "GET", "/users/anna", "", http.StatusOK)
	if got["name"] != "anna" || got["showSpending"] != false || got["spent"] != nil || got["days"] != nil {
		t.Fatalf("private profile: %v", got)
	}

	call("anna", "PUT", "/settings", `{"showSpending":true}`, http.StatusOK)
	got = call("boris", "GET", "/users/anna?zone=Europe/Moscow", "", http.StatusOK)
	days, _ := got["days"].([]any)
	if got["spent"] != 1500.0 || len(days) != 1 {
		t.Fatalf("public profile: %v", got)
	}
	for _, private := range []string{"balance", "reserved", "entries", "added"} {
		if _, ok := got[private]; ok {
			t.Fatalf("%s is shown: %v", private, got)
		}
	}

	call("boris", "GET", "/users/nobody", "", http.StatusNotFound)
	call("boris", "GET", "/users/anna?zone=Mars", "", http.StatusBadRequest)
	r := httptest.NewRequest("GET", "/api/users/anna", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("without a session: %d", w.Code)
	}
}
