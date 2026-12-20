package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
)

// fakeKeycloak knows only how to find accounts. The admin API is closed without its token.
func fakeKeycloak(t *testing.T, accounts map[string]keycloak.Account) *keycloak.Client {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			writeJSON(w, 200, map[string]string{"access_token": "admin"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer admin" || r.URL.Query().Get("exact") != "true" {
			w.WriteHeader(401)
			return
		}
		found := []keycloak.Account{}
		if a, ok := accounts[r.URL.Query().Get("username")]; ok {
			found = append(found, a)
		}
		writeJSON(w, 200, found)
	}))
	t.Cleanup(server.Close)
	return keycloak.New(server.URL, "secret")
}

func TestInvitesPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, db := testStore(t, ctx)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	accounts := map[string]keycloak.Account{}
	for _, name := range []string{"owner", "friend", "other", "banned", "newcomer"} {
		accounts[name] = keycloak.Account{ID: uuid.NewString(), Name: name, Enabled: name != "banned"}
	}
	handler := New(ctx, s, queue.New(s, ""), fakeKeycloak(t, accounts), noRedis(t))
	server := httptest.NewServer(handler)
	defer server.Close()
	login := func(name string) string {
		token, err := s.CreateSession(ctx, accounts[name].ID, name, "")
		must(err)
		return token
	}
	owner, friend, other := login("owner"), login("friend"), login("other")
	call := func(token, method, path, body string, want int, out any) {
		t.Helper()
		r := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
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
		select id, 'castle', 1, '["minecraft:air"]' from users where name = 'owner' returning id`).Scan(&project))
	path := "/maps/" + project
	type inviteList []struct{ ID, MapID, MapName, Owner string }
	pending := func(token string) (list inviteList) {
		t.Helper()
		call(token, "GET", "/invites", "", 200, &list)
		return list
	}

	// Who can be invited.
	for name, want := range map[string]int{
		"nobody": 404, "banned": 404, "x": 404, "a&exact=false": 404, "owner": 409, "newcomer": 204, " Friend ": 204,
	} {
		call(owner, "POST", path+"/invites", `{"name":`+strconv.Quote(name)+`}`, want, nil)
	}
	call(other, "POST", path+"/invites", `{"name":"friend"}`, 404, nil)

	// An invite alone gives no access, and only its receiver can answer.
	got := pending(friend)
	if len(got) != 1 || got[0].Owner != "owner" || got[0].MapName != "castle" || got[0].MapID != project {
		t.Fatalf("invites: %+v", got)
	}
	call(friend, "GET", path, "", 404, nil)
	call(other, "POST", "/invites/"+got[0].ID+"/accept", "", 404, nil)
	call(other, "POST", "/invites/"+got[0].ID+"/decline", "", 404, nil)
	if len(pending(other)) != 0 {
		t.Fatal("somebody else's invite is visible")
	}

	// Inviting again only makes it fresh. An expired one cannot be accepted.
	call(owner, "POST", path+"/invites", `{"name":"friend"}`, 204, nil)
	if again := pending(friend); len(again) != 1 || again[0].ID != got[0].ID {
		t.Fatalf("after the second invite: %+v", again)
	}
	_, err := db.Exec("update map_invites set expires_at = now() - interval '1 second' where id = $1", got[0].ID)
	must(err)
	if len(pending(friend)) != 0 {
		t.Fatal("an expired invite is visible")
	}
	call(friend, "POST", "/invites/"+got[0].ID+"/accept", "", 404, nil)

	// Declined, taken back, accepted. The second answer fails.
	invite := func() string {
		t.Helper()
		call(owner, "POST", path+"/invites", `{"name":"friend"}`, 204, nil)
		return pending(friend)[0].ID
	}
	id := invite()
	call(friend, "POST", "/invites/"+id+"/decline", "", 200, nil)
	call(friend, "POST", "/invites/"+id+"/accept", "", 404, nil)
	id = invite()
	call(friend, "DELETE", path+"/invites/"+id, "", 404, nil)
	call(owner, "DELETE", path+"/invites/"+id, "", 204, nil)
	call(friend, "POST", "/invites/"+id+"/accept", "", 404, nil)
	id = invite()
	call(friend, "POST", "/invites/"+id+"/accept", "", 200, nil)
	call(friend, "POST", "/invites/"+id+"/accept", "", 404, nil)
	call(friend, "GET", path, "", 200, nil)
	call(owner, "POST", path+"/invites", `{"name":"friend"}`, 409, nil)

	// An editor sees people, but not the invites, and cannot manage them.
	var people struct {
		Me      int64
		Members []struct {
			ID    int64
			Name  string
			Owner bool
		}
		Invites []struct{ ID, Name string }
	}
	call(friend, "GET", path+"/members", "", 200, &people)
	if len(people.Members) != 2 || !people.Members[0].Owner || people.Members[1].ID != people.Me || len(people.Invites) != 0 {
		t.Fatalf("editor sees %+v", people)
	}
	ownerID, friendID := people.Members[0].ID, people.Me
	call(friend, "POST", path+"/invites", `{"name":"other"}`, 403, nil)
	call(friend, "DELETE", path+"/members/"+strconv.FormatInt(ownerID, 10), "", 403, nil)
	call(owner, "DELETE", path+"/members/"+strconv.FormatInt(ownerID, 10), "", 404, nil)
	call(owner, "GET", path+"/members", "", 200, &people)
	if len(people.Invites) != 1 || people.Invites[0].Name != "newcomer" {
		t.Fatalf("owner sees %+v", people)
	}
	call(friend, "DELETE", path+"/invites/"+people.Invites[0].ID, "", 403, nil)

	// The open project of a removed editor closes, their requests in it are canceled.
	_, err = db.Exec("update users set balance = 100000 where id = $1", friendID)
	must(err)
	call(friend, "POST", path+"/chats", `{"prompt":"tree"}`, 201, nil)
	conn, _, err := websocket.Dial(ctx, "ws"+server.URL[4:]+"/ws", nil)
	must(err)
	defer conn.CloseNow()
	must(conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth","token":"`+friend+`"}`)))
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
	call(owner, "DELETE", path+"/members/"+strconv.FormatInt(friendID, 10), "", 204, nil)
	waitFor(`"not_found"`)
	call(friend, "GET", path, "", 404, nil)
	var status string
	var reserved int
	must(db.QueryRow("select g.status, u.reserved from generations g, users u where u.id = $1", friendID).Scan(&status, &reserved))
	if status != "canceled" || reserved != 0 {
		t.Fatalf("request is %s, reserved %d", status, reserved)
	}

	// An editor can leave.
	call(friend, "POST", "/invites/"+invite()+"/accept", "", 200, nil)
	call(friend, "DELETE", path+"/members/"+strconv.FormatInt(friendID, 10), "", 204, nil)
	call(friend, "GET", path, "", 404, nil)
}
