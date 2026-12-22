package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
	"github.com/evyz/litematic-ai/services/api/internal/store"
)

func TestTexturePacksPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, db := testStore(t, ctx)
	bucket := testFiles(t, ctx)
	handler := New(ctx, s, queue.New(s, ""), keycloak.New("", ""), noRedis(t), WithFiles(bucket))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	tokens := map[string]string{}
	for _, name := range []string{"owner", "other"} {
		token, err := s.CreateSession(ctx, uuid.NewString(), name, "")
		must(err)
		tokens[name] = token
	}
	send := func(who string, r *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		if who != "" {
			r.Header.Set("Authorization", "Bearer "+tokens[who])
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s %s: got %d, want %d: %s", who, r.Method, r.URL, w.Code, want, w.Body)
		}
		return w
	}
	call := func(who, method, path string, want int) []byte {
		t.Helper()
		return send(who, httptest.NewRequest(method, "/api"+path, nil), want).Body.Bytes()
	}
	upload := func(who, filename string, files map[string][]byte, want int) store.TexturePack {
		t.Helper()
		var archive bytes.Buffer
		zw := zip.NewWriter(&archive)
		for name, data := range files {
			f, err := zw.Create(name)
			must(err)
			f.Write(data)
		}
		must(zw.Close())
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("file", filename)
		must(err)
		part.Write(archive.Bytes())
		must(form.Close())
		r := httptest.NewRequest("POST", "/api/packs", &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		var p store.TexturePack
		if w := send(who, r, want); want == http.StatusCreated {
			must(json.Unmarshal(w.Body.Bytes(), &p))
		}
		return p
	}
	var picture bytes.Buffer
	must(png.Encode(&picture, image.NewNRGBA(image.Rect(0, 0, 32, 32))))
	stone := picture.Bytes()

	p := upload("owner", "Golden 32x.zip", map[string][]byte{
		"pack.mcmeta": []byte(`{"pack":{"description":"Shiny"}}`),
		"pack.png":    stone,
		"assets/minecraft/textures/block/stone.png": stone,
		"assets/minecraft/textures/block/dirt.png":  stone,
	}, http.StatusCreated)
	if p.Name != "Golden 32x" || p.Description != "Shiny" || p.Resolution != 32 || p.Count != 2 || !p.HasIcon {
		t.Fatalf("pack %+v", p)
	}
	upload("owner", "empty.zip", map[string][]byte{"readme.txt": []byte("hi")}, http.StatusUnprocessableEntity)

	// The pictures need no login, the names come only to the owner.
	got := send("", httptest.NewRequest("GET", "/api/packs/"+p.ID+"/textures/minecraft/stone.png", nil), 200)
	if !bytes.Equal(got.Body.Bytes(), stone) || !strings.Contains(got.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("texture: %d bytes, %q", got.Body.Len(), got.Header().Get("Cache-Control"))
	}
	send("", httptest.NewRequest("GET", "/api/packs/"+p.ID+"/icon", nil), 200)
	send("", httptest.NewRequest("GET", "/api/packs/"+p.ID+"/textures/minecraft/gold.png", nil), 404)
	send("", httptest.NewRequest("GET", "/api/packs/"+p.ID+"/textures/minecraft/..%2Fpack.png", nil), 404)
	var full store.TexturePack
	must(json.Unmarshal(call("owner", "GET", "/packs/"+p.ID, 200), &full))
	if strings.Join(full.Textures, ",") != "minecraft:dirt,minecraft:stone" {
		t.Fatalf("textures %v", full.Textures)
	}
	call("other", "GET", "/packs/"+p.ID, 404)
	if list := string(call("other", "GET", "/packs", 200)); list != "[]\n" {
		t.Fatalf("other sees %s", list)
	}
	var list []store.TexturePack
	must(json.Unmarshal(call("owner", "GET", "/packs", 200), &list))
	if len(list) != 1 || list[0].Count != 2 || list[0].Textures != nil {
		t.Fatalf("list %+v", list)
	}

	// Only an own pack can be chosen. Deleting it brings back the bundled textures.
	choose := func(who, body string, want int) {
		t.Helper()
		send(who, httptest.NewRequest("PUT", "/api/settings/texture-pack", strings.NewReader(body)), want)
	}
	chosen := func(who string) *string {
		t.Helper()
		var settings store.Settings
		must(json.Unmarshal(call(who, "GET", "/settings", 200), &settings))
		return settings.TexturePack
	}
	choose("other", `{"id":"`+p.ID+`"}`, 404)
	choose("owner", `{"id":"x"}`, 404)
	choose("owner", `{"id":"`+p.ID+`"}`, 204)
	if got := chosen("owner"); got == nil || *got != p.ID {
		t.Fatalf("chosen %v", got)
	}
	// Saving other settings keeps the pack.
	send("owner", httptest.NewRequest("PUT", "/api/settings", strings.NewReader(`{"showSpending":true}`)), 200)
	if chosen("owner") == nil || chosen("other") != nil {
		t.Fatal("the pack is lost")
	}

	// A published pack is seen and may be chosen by everyone, after the author confirms the rights.
	publish := func(who, body string, want int) []byte {
		t.Helper()
		return send(who, httptest.NewRequest("POST", "/api/packs/"+p.ID+"/publish", strings.NewReader(body)), want).Body.Bytes()
	}
	feed := func(who, query string) (out struct {
		Packs []store.TexturePack
		Next  int64
	}) {
		t.Helper()
		must(json.Unmarshal(call(who, "GET", "/community/packs"+query, 200), &out))
		return out
	}
	publish("owner", `{"rights":false}`, 422)
	publish("other", `{"rights":true}`, 404)
	var shared store.TexturePack
	must(json.Unmarshal(publish("owner", `{"rights":true}`, 200), &shared))
	if shared.PublishedAt == nil || shared.Author != "owner" || !shared.Mine {
		t.Fatalf("published %+v", shared)
	}
	publish("owner", `{"rights":true}`, 200)
	if got := feed("other", "").Packs; len(got) != 1 || got[0].ID != p.ID || got[0].Mine || got[0].Textures != nil || got[0].Count != 2 {
		t.Fatalf("feed %+v", got)
	}
	if got := feed("other", "?author=other").Packs; len(got) != 0 {
		t.Fatalf("feed of other %+v", got)
	}
	call("other", "GET", "/community/packs?before=x", 400)
	call("other", "GET", "/packs/"+p.ID, 200)
	choose("other", `{"id":"`+p.ID+`"}`, 204)

	// Taking it back takes it from those who chose it, but not from the author.
	call("other", "DELETE", "/packs/"+p.ID+"/publish", 404)
	call("owner", "DELETE", "/packs/"+p.ID+"/publish", 204)
	if chosen("other") != nil || chosen("owner") == nil {
		t.Fatal("unpublishing changed the wrong choice")
	}
	call("other", "GET", "/packs/"+p.ID, 404)
	choose("other", `{"id":"`+p.ID+`"}`, 404)
	if got := feed("other", "").Packs; len(got) != 0 {
		t.Fatalf("feed after unpublishing %+v", got)
	}
	publish("owner", `{"rights":true}`, 200)
	choose("other", `{"id":"`+p.ID+`"}`, 204)

	// Only the owner deletes, and then the pictures are gone too.
	call("other", "DELETE", "/packs/"+p.ID, 404)
	call("owner", "DELETE", "/packs/"+p.ID, 204)
	call("owner", "DELETE", "/packs/"+p.ID, 404)
	send("", httptest.NewRequest("GET", "/api/packs/"+p.ID+"/textures/minecraft/stone.png", nil), 404)
	if chosen("owner") != nil || chosen("other") != nil {
		t.Fatal("a deleted pack is still chosen")
	}
	choose("owner", `{"id":null}`, 204)

	// A user keeps at most MaxPacks.
	var owner int64
	must(db.QueryRow("select id from users where name = 'owner'").Scan(&owner))
	for i := range store.MaxPacks {
		_, err := db.Exec(`insert into texture_packs (id, user_id, name, resolution, textures, has_icon, size)
			values ($1, $2, $3, 16, '[]', false, 0)`, uuid.NewString(), owner, "pack "+string(rune('a'+i)))
		must(err)
	}
	upload("owner", "one more.zip", map[string][]byte{"assets/minecraft/textures/block/stone.png": stone}, http.StatusConflict)

	// The feed comes in pages.
	_, err := db.Exec("update texture_packs set published_seq = nextval('texture_pack_publications'), published_at = now()")
	must(err)
	for range store.PackPage + 1 - store.MaxPacks {
		_, err := db.Exec(`insert into texture_packs (id, user_id, name, resolution, textures, has_icon, size, published_seq)
			select $1, id, 'shared', 16, '[]', false, 0, nextval('texture_pack_publications') from users where name = 'other'`,
			uuid.NewString())
		must(err)
	}
	first := feed("owner", "")
	if len(first.Packs) != store.PackPage || first.Next == 0 || first.Packs[0].Author != "other" {
		t.Fatalf("first page: %d packs, next %d", len(first.Packs), first.Next)
	}
	if rest := feed("owner", fmt.Sprintf("?before=%d", first.Next)); len(rest.Packs) != 1 || rest.Next != 0 {
		t.Fatalf("second page: %d packs, next %d", len(rest.Packs), rest.Next)
	}
}
