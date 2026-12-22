package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
	"github.com/evyz/litematic-ai/services/api/internal/store"
	"github.com/google/uuid"
)

func TestWalletPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, db := testStore(t, ctx)
	var keycloakID string
	must(db.QueryRow("select keycloak_id from users where name='test'").Scan(&keycloakID))
	token, err := s.CreateSession(ctx, keycloakID, "test", "")
	must(err)
	other, err := s.CreateSession(ctx, uuid.NewString(), "other", "")
	must(err)
	session, err := s.SessionByToken(ctx, token)
	must(err)
	u := session.User
	var project string
	must(db.QueryRow("insert into maps(user_id,name,data_version,palette) values ($1,'test',1,'[]') returning id", u.ID).Scan(&project))
	check := func() {
		t.Helper()
		var ok bool
		err := db.QueryRow(`select balance=coalesce((select sum(tokens) from wallet_entries where user_id=u.id),0)
and reserved=coalesce((select sum(reserved_tokens) from generations g join chats c on c.id=g.chat_id where c.user_id=u.id and status in ('running','queued')),0)
and reserved<=balance from users u where id=$1`, u.ID).Scan(&ok)
		if err != nil || !ok {
			t.Errorf("wallet invariant failed: %v", err)
		}
	}
	expect := func(balance, reserved int64) {
		t.Helper()
		check()
		w, err := s.Wallet(ctx, u.ID)
		must(err)
		if w.Balance != balance || w.Reserved != reserved {
			t.Fatalf("got %d/%d want %d/%d", w.Balance, w.Reserved, balance, reserved)
		}
	}
	t.Setenv("PAYMENTS_MOCK", "false")
	handler := New(ctx, s, queue.New(s, ""), keycloak.New("", ""), noRedis(t))
	post := func(path, body, key string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		mac := hmac.New(sha256.New, []byte(key))
		mac.Write([]byte(body))
		r.Header.Set("X-Signature", hex.EncodeToString(mac.Sum(nil)))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", path, w.Code, want, w.Body.String())
		}
		check()
		return w.Body.String()
	}
	const create = "wallet/payments"
	const hook = "payments/webhook"
	post(create, "", "", 404)
	post(hook, "{}", "key", 404)
	post("maps/"+project+"/chats", `{"prompt":"tree"}`, "", 402)
	t.Log("mock disabled: 404/404, insufficient funds: 402")
	t.Setenv("PAYMENTS_MOCK", "true")
	t.Setenv("PAYMENTS_SECRET", "key")
	handler = New(ctx, s, queue.New(s, ""), keycloak.New("", ""), noRedis(t))
	server := httptest.NewServer(handler)
	defer server.Close()
	read := func(c *websocket.Conn) {
		_, data, err := c.Read(ctx)
		must(err)
		if string(data) != `{"type":"wallet"}` {
			t.Fatal(string(data))
		}
	}
	connect := func(tok string) *websocket.Conn {
		c, _, err := websocket.Dial(ctx, "ws"+server.URL[4:]+"/ws", nil)
		must(err)
		must(c.Write(ctx, websocket.MessageText, []byte(fmt.Sprintf(`{"type":"auth","token":%q}`, tok))))
		read(c)
		return c
	}
	a, b := connect(token), connect(other)
	defer a.CloseNow()
	defer b.CloseNow()
	var link struct{ URL string }
	must(json.Unmarshal([]byte(post(create, "", "", 201)), &link))
	_, id, _ := strings.Cut(link.URL, "paymentId=")
	body := fmt.Sprintf(`{"paymentId":%q,"tokens":30000}`, id)
	post(hook, body, "bad", 401)
	expect(0, 0)
	post(hook, body, "key", 204)
	read(a)
	expect(30000, 0)
	post(hook, body, "key", 204)
	expect(30000, 0)
	post(hook, strings.Replace(body, "30000", "30001", 1), "key", 409)
	expect(30000, 0)
	short, stop := context.WithTimeout(ctx, 200*time.Millisecond)
	defer stop()
	if _, _, err = b.Read(short); err == nil || short.Err() != context.DeadlineExceeded {
		t.Fatalf("other socket: %v", err)
	}
	t.Log("webhook: 401, 204, 204, 409; balance 30000; wallet event only for owner")
	a.CloseNow()
	results := make(chan error, 12)
	for range 12 {
		go func() { _, err := s.StartChat(ctx, u.ID, project, "tree"); check(); results <- err }()
	}
	accepted := 0
	for range 12 {
		err := <-results
		if err == nil {
			accepted++
		} else if err != store.ErrFunds {
			t.Fatal(err)
		}
	}
	if accepted != 3 {
		t.Fatal(accepted)
	}
	expect(30000, 30000)
	t.Log("12 concurrent requests: 3 accepted, 9 rejected, reserved 30000/30000")
	jobs, err := s.Jobs(ctx, u.ID)
	must(err)
	for _, j := range jobs {
		_, err = s.Cancel(ctx, u.ID, j.ID)
		must(err)
		check()
	}
	balance := int64(30000)
	expect(balance, 0)
	start := func() store.Result {
		_, err := s.StartChat(ctx, u.ID, project, "tree")
		must(err)
		expect(balance, 12000)
		var task store.Task
		started, err := s.StartNext(ctx, 1, func(job store.Task) error { task = job; return nil })
		must(err)
		if !started || task.Budget != 12000 {
			t.Fatal("wrong budget")
		}
		check()
		return store.Result{ID: task.ID, Plan: json.RawMessage(`{"parts":[]}`), InputTokens: 20, OutputTokens: 10, Attempts: 2}
	}
	r := start()
	r.Error = "Not enough tokens"
	must(s.Finish(ctx, r))
	expect(balance, 0)
	g, err := s.Generation(ctx, u.ID, r.ID)
	must(err)
	if g.InputTokens+g.OutputTokens != 30 || g.Status != "failed" {
		t.Fatal(g)
	}
	start()
	n, err := s.FailStale(ctx, 0)
	must(err)
	if n != 1 {
		t.Fatal(n)
	}
	expect(balance, 0)
	t.Log("cancel, failure and timeout released reservations; failed usage saved")
	for _, stale := range []bool{false, true} {
		for range 50 {
			r := start()
			ready := make(chan struct{})
			go func() { <-ready; err := s.Finish(ctx, r); check(); results <- err }()
			go func() {
				<-ready
				var err error
				if stale {
					_, err = s.FailStale(ctx, 0)
				} else {
					_, err = s.Cancel(ctx, u.ID, r.ID)
				}
				check()
				results <- err
			}()
			close(ready)
			must(<-results)
			must(<-results)
			g, err := s.Generation(ctx, u.ID, r.ID)
			must(err)
			if g.Status == "done" {
				balance -= 30
			} else if (stale && g.Status != "failed") || (!stale && g.Status != "canceled") {
				t.Fatal(g.Status)
			}
			expect(balance, 0)
			must(s.Finish(ctx, r))
			expect(balance, 0)
		}
		t.Logf("50 Finish races with FailStale=%t, duplicate results and invariants passed", stale)
	}
	r = start()
	r.InputTokens = 15000
	must(s.Finish(ctx, r))
	expect(balance-12000, 0)
	must(s.Finish(ctx, r))
	expect(balance-12000, 0)
	t.Log("overrun capped at 12000, duplicate result ignored")
	for range 51 {
		payment, err := s.CreatePayment(ctx, u.ID)
		must(err)
		must(s.Pay(ctx, payment, 1))
		check()
	}
	first, err := s.Wallet(ctx, u.ID)
	must(err)
	if len(first.Entries) != 50 || !first.HasMore || first.Added != 30051 || first.Spent != 30000-balance+12000 {
		t.Fatal("incorrect totals or page size")
	}
	second, err := s.WalletPage(ctx, u.ID, first.Entries[49].ID, store.HistoryAll)
	must(err)
	entry := second.Entries[1]
	if entry.Prompt != "tree" || entry.Project != "test" || entry.InputTokens+entry.OutputTokens != 15010 || entry.Tokens != -12000 || entry.BalanceAfter != balance-12000 {
		t.Fatal(entry)
	}
	otherSession, err := s.SessionByToken(ctx, other)
	must(err)
	otherUser := otherSession.User
	private, err := s.WalletPage(ctx, otherUser.ID, first.Entries[49].ID, store.HistoryAll)
	must(err)
	if len(private.Entries) != 0 || private.Added != 0 || private.Spent != 0 {
		t.Fatal("history leaked")
	}
	days, err := s.DailySpending(ctx, u.ID, "Europe/Moscow")
	must(err)
	var total int64
	for _, d := range days {
		total += d.Tokens
	}
	if total != first.Spent {
		t.Fatalf("daily sum %d, expected %d", total, first.Spent)
	}
	empty, err := s.DailySpending(ctx, otherUser.ID, "UTC")
	must(err)
	if len(empty) != 0 {
		t.Fatal("daily spending leaked")
	}
	t.Log("daily spending matches charges across all pages and excludes top-ups")
	t.Log("history pagination, prompt, usage, balance, totals and isolation passed")
}

func TestWelcomeTokensPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, db := testStore(t, ctx)
	s.WelcomeTokens = 10000
	keycloakID := uuid.NewString()
	token, err := s.CreateSession(ctx, keycloakID, "welcome", "")
	must(err)
	// A second login and a second grant change nothing.
	_, err = s.CreateSession(ctx, keycloakID, "welcome", "")
	must(err)
	session, err := s.SessionByToken(ctx, token)
	must(err)
	u := session.User
	must(s.GrantWelcome(ctx, u.ID, 10000))
	w, err := s.Wallet(ctx, u.ID)
	must(err)
	if w.Balance != 10000 || w.Added != 10000 || len(w.Entries) != 1 || w.Entries[0].Kind != "welcome" || w.Entries[0].BalanceAfter != 10000 {
		t.Fatalf("welcome tokens: %+v", w)
	}

	t.Setenv("PAYMENTS_MOCK", "false")
	handler := New(ctx, s, queue.New(s, ""), keycloak.New("", ""), noRedis(t))
	call := func(method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
	var credits []store.Entry
	must(json.Unmarshal([]byte(call("GET", "wallet/credits", "", 200)), &credits))
	if len(credits) != 1 || credits[0].Kind != "welcome" || credits[0].Tokens != 10000 {
		t.Fatalf("credits: %+v", credits)
	}

	// A charge is spending history, not a notification.
	var project, chat, generation string
	must(db.QueryRow("insert into maps(user_id,name,data_version,palette) values ($1,'p',1,'[]') returning id", u.ID).Scan(&project))
	must(db.QueryRow("insert into chats(user_id,map_id,title) values ($1,$2,'tree') returning id", u.ID, project).Scan(&chat))
	must(db.QueryRow("insert into generations(chat_id,prompt,status) values ($1,'tree','done') returning id", chat).Scan(&generation))
	_, err = db.Exec("insert into wallet_entries(user_id,kind,tokens,balance_after,generation_id) values ($1,'generation',-100,9900,$2)", u.ID, generation)
	must(err)
	_, err = db.Exec("update users set balance=9900 where id=$1", u.ID)
	must(err)
	page := func(history string) []store.Entry {
		t.Helper()
		var w store.Wallet
		must(json.Unmarshal([]byte(call("GET", "wallet?history="+history, "", 200)), &w))
		return w.Entries
	}
	if got := page("credits"); len(got) != 1 || got[0].Kind != "welcome" {
		t.Fatalf("credits history: %+v", got)
	}
	if got := page("spending"); len(got) != 1 || got[0].Kind != "generation" || got[0].Prompt != "tree" {
		t.Fatalf("spending history: %+v", got)
	}
	if got := page(""); len(got) != 2 {
		t.Fatalf("whole history: %+v", got)
	}
	call("GET", "wallet?history=other", "", 400)
	must(json.Unmarshal([]byte(call("GET", "wallet/credits", "", 200)), &credits))
	if len(credits) != 1 {
		t.Fatalf("a charge became a notification: %+v", credits)
	}

	// Seen credits are gone, a number past the last entry does not hide future ones.
	call("POST", "wallet/credits/seen", `{"upTo":"999999999"}`, 204)
	must(json.Unmarshal([]byte(call("GET", "wallet/credits", "", 200)), &credits))
	if len(credits) != 0 {
		t.Fatalf("seen credits: %+v", credits)
	}
	var seen int64
	must(db.QueryRow("select credits_seen from users where id=$1", u.ID).Scan(&seen))
	var last int64
	must(db.QueryRow("select max(id) from wallet_entries where user_id=$1", u.ID).Scan(&last))
	if seen != last {
		t.Fatalf("credits_seen %d, last entry %d", seen, last)
	}
}
