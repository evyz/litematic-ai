package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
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

	// Only the owner deletes, and then the pictures are gone too.
	call("other", "DELETE", "/packs/"+p.ID, 404)
	call("owner", "DELETE", "/packs/"+p.ID, 204)
	call("owner", "DELETE", "/packs/"+p.ID, 404)
	send("", httptest.NewRequest("GET", "/api/packs/"+p.ID+"/textures/minecraft/stone.png", nil), 404)

	// A user keeps at most MaxPacks.
	var owner int64
	must(db.QueryRow("select id from users where name = 'owner'").Scan(&owner))
	for i := range store.MaxPacks {
		_, err := db.Exec(`insert into texture_packs (id, user_id, name, resolution, textures, has_icon, size)
			values ($1, $2, $3, 16, '[]', false, 0)`, uuid.NewString(), owner, "pack "+string(rune('a'+i)))
		must(err)
	}
	upload("owner", "one more.zip", map[string][]byte{"assets/minecraft/textures/block/stone.png": stone}, http.StatusConflict)
}
