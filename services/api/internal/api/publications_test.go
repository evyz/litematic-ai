package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
	"github.com/evyz/litematic-ai/services/api/internal/store"
)

func TestPublicationsPostgres(t *testing.T) {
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
	for _, name := range []string{"author", "editor", "reader"} {
		token, err := s.CreateSession(ctx, uuid.NewString(), name, "")
		must(err)
		session, err := s.SessionByToken(ctx, token)
		must(err)
		tokens[name], ids[name] = token, session.UserID
	}
	send := func(who string, r *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		r.Header.Set("Authorization", "Bearer "+tokens[who])
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %s %s: got %d, want %d: %s", who, r.Method, r.URL, w.Code, want, w.Body)
		}
		return w
	}
	call := func(who, method, path string, body string, want int) []byte {
		t.Helper()
		return send(who, httptest.NewRequest(method, "/api"+path, strings.NewReader(body)), want).Body.Bytes()
	}
	form := func(who, path string, fields map[string]string, files map[string][]byte, want int) []byte {
		t.Helper()
		var body bytes.Buffer
		f := multipart.NewWriter(&body)
		for name, value := range fields {
			must(f.WriteField(name, value))
		}
		for name, data := range files {
			part, err := f.CreateFormFile(name, name)
			must(err)
			_, err = part.Write(data)
			must(err)
		}
		must(f.Close())
		r := httptest.NewRequest("POST", "/api"+path, &body)
		r.Header.Set("Content-Type", f.FormDataContentType())
		return send(who, r, want).Body.Bytes()
	}
	parse := func(data []byte, out any) {
		t.Helper()
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%v: %s", err, data)
		}
	}
	type publication struct {
		ID                            int64
		Title, Description, Author    string
		Width, Height, Length, Blocks int
		HasPreview, Mine              bool
	}
	type feed struct {
		Publications []publication
		HasMore      bool
	}

	house, err := os.ReadFile("../../../../mocks/Ivys_Starter_House-from-abfielder.litematic")
	must(err)
	var project struct{ ID string }
	parse(form("author", "/maps", map[string]string{"name": "House"}, map[string][]byte{"file": house}, 201), &project)
	_, err = db.Exec("insert into map_members values ($1, $2)", project.ID, ids["editor"])
	must(err)
	path := "/maps/" + project.ID
	publish := path + "/versions/1/publish"
	fields := map[string]string{"title": " Starter house ", "description": "Small.\nCozy."}

	// Only the owner publishes, and only what makes sense.
	form("reader", publish, fields, nil, 404)
	form("editor", publish, fields, nil, 403)
	form("author", path+"/versions/7/publish", fields, nil, 404)
	form("author", publish, map[string]string{"title": " "}, nil, 400)
	form("author", publish, map[string]string{"title": strings.Repeat("a", 101)}, nil, 400)
	form("author", publish, map[string]string{"title": "a", "description": strings.Repeat("a", 1001)}, nil, 400)
	form("author", publish, fields, map[string][]byte{"preview": []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}, 400)
	form("author", publish, fields, map[string][]byte{"preview": make([]byte, maxPreview+1)}, 413)

	var picture bytes.Buffer
	must(png.Encode(&picture, image.NewGray(image.Rect(0, 0, 4, 4))))
	var first publication
	parse(form("author", publish, fields, map[string][]byte{"preview": picture.Bytes()}, 201), &first)
	if first.Title != "Starter house" || first.Description != "Small.\nCozy." || first.Author != "author" || !first.HasPreview ||
		!first.Mine || first.Blocks == 0 || first.Width == 0 || first.Height == 0 || first.Length == 0 {
		t.Fatalf("published: %+v", first)
	}
	form("author", publish, fields, nil, 409)
	var versions []store.Version
	parse(call("author", "GET", path+"/versions", "", 200), &versions)
	if versions[0].PublicationID == nil || *versions[0].PublicationID != first.ID {
		t.Fatalf("version: %+v", versions[0])
	}

	// Everyone sees the build and gets the same file, but the project stays closed.
	one := fmt.Sprintf("/publications/%d", first.ID)
	var seen publication
	parse(call("reader", "GET", one, "", 200), &seen)
	if seen.Mine || seen.Blocks != first.Blocks || seen.Author != "author" {
		t.Fatalf("seen: %+v", seen)
	}
	if strings.Contains(string(call("reader", "GET", one, "", 200)), project.ID) {
		t.Fatal("the id of the project is shown")
	}
	call("reader", "GET", path, "", 404)
	if !bytes.Equal(call("reader", "GET", one+"/file", "", 200), house) {
		t.Fatal("another file")
	}
	if !bytes.Equal(call("reader", "GET", one+"/preview", "", 200), picture.Bytes()) {
		t.Fatal("another picture")
	}
	r := httptest.NewRequest("GET", "/api"+one, nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("without a session: %d", w.Code)
	}

	// The build for the viewer is the same as in the project.
	plain := call("reader", "GET", one+"/world", "", 200)
	r = httptest.NewRequest("GET", "/api"+one+"/world", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	packed := send("reader", r, 200).Body.Bytes()
	unpacked, err := gzip.NewReader(bytes.NewReader(packed))
	must(err)
	data, err := io.ReadAll(unpacked)
	must(err)
	if !bytes.Equal(plain, data) {
		t.Fatal("gzip changed the build")
	}
	t.Logf("world: %d bytes, gzip %d", len(plain), len(packed))
	size := binary.LittleEndian.Uint32(plain)
	var header, details struct {
		Palette []string
		Columns []store.Column
	}
	parse(plain[4:4+size], &header)
	parse(call("author", "GET", path, "", 200), &details)
	if fmt.Sprint(header) != fmt.Sprint(details) {
		t.Fatalf("header: %v, project: %v", header, details)
	}
	frames := plain[4+size:]
	var sections int
	must(db.QueryRow("select count(*) from map_chunks where map_id = $1", project.ID).Scan(&sections))
	if len(frames) != sections*8206 {
		t.Fatalf("%d bytes for %d sections", len(frames), sections)
	}
	for ; len(frames) > 0; frames = frames[8206:] {
		position := func(i int) int32 { return int32(binary.LittleEndian.Uint32(frames[2+4*i:])) }
		var want []byte
		must(db.QueryRow("select data from map_chunks where map_id = $1 and cx = $2 and cy = $3 and cz = $4",
			project.ID, position(0), position(1), position(2)).Scan(&want))
		if !bytes.Equal(frames[14:8206], want) {
			t.Fatal("another section")
		}
	}

	// A copy is an own project, edits of one do not change the other or the publication.
	var made struct{ ID string }
	parse(call("reader", "POST", one+"/copy", "", 201), &made)
	var copied struct {
		Name   string
		Mine   bool
		Origin *store.Origin
	}
	open := func() {
		t.Helper()
		copied.Origin = nil
		parse(call("reader", "GET", "/maps/"+made.ID, "", 200), &copied)
	}
	open()
	if copied.Name != "Starter house" || !copied.Mine || copied.Origin == nil ||
		*copied.Origin != (store.Origin{ID: first.ID, Title: "Starter house", Author: "author", Published: true}) {
		t.Fatalf("copy: %+v %+v", copied, copied.Origin)
	}
	call("author", "GET", "/maps/"+made.ID, "", 404)
	call("reader", "POST", "/maps/"+made.ID+"/edits", `{"type":"fill","from":[0,0,0],"to":[3,3,3],"block":"stone"}`, 200)
	call("author", "POST", path+"/edits", `{"type":"fill","from":[0,0,0],"to":[1,1,1],"block":"dirt"}`, 200)
	if !bytes.Equal(call("reader", "GET", one+"/world", "", 200), plain) {
		t.Fatal("an edit changed the publication")
	}
	if strings.Contains(string(call("author", "GET", path, "", 200)), "origin") {
		t.Fatal("the project is not a copy")
	}

	// Only the author takes it back. The copy stays and still shows whose build it was.
	call("reader", "DELETE", one, "", 403)
	call("author", "DELETE", one, "", 204)
	for _, p := range []string{one, one + "/file", one + "/preview", one + "/world"} {
		call("reader", "GET", p, "", 404)
	}
	call("reader", "POST", one+"/copy", "", 404)
	call("author", "DELETE", one, "", 404)
	open()
	if copied.Origin == nil || copied.Origin.Published || copied.Origin.Author != "author" {
		t.Fatalf("origin: %+v", copied.Origin)
	}
	var second publication
	parse(form("author", publish, fields, nil, 201), &second)
	if second.HasPreview {
		t.Fatal("there was no picture")
	}
	call("reader", "GET", fmt.Sprintf("/publications/%d/preview", second.ID), "", 404)

	// It does not depend on the project.
	call("author", "DELETE", path, "", 204)
	call("reader", "GET", fmt.Sprintf("/publications/%d/world", second.ID), "", 200)

	// The feed goes from the newest, page by page.
	_, err = db.Exec(`insert into publications (user_id, map_id, version, title, description, width, height, length, blocks, file)
		select $1, $2, n + 1, 'build ' || n, '', 1, 1, 1, 1, 'x' from generate_series(1, $3) n`, ids["reader"], made.ID, store.PublicationPage)
	must(err)
	var page feed
	parse(call("editor", "GET", "/publications", "", 200), &page)
	if len(page.Publications) != store.PublicationPage || !page.HasMore || page.Publications[0].Title != fmt.Sprintf("build %d", store.PublicationPage) {
		t.Fatalf("first page: %+v", page)
	}
	last := page.Publications[len(page.Publications)-1].ID
	page = feed{}
	parse(call("editor", "GET", fmt.Sprintf("/publications?before=%d", last), "", 200), &page)
	if len(page.Publications) != 1 || page.HasMore || page.Publications[0].ID != second.ID {
		t.Fatalf("second page: %+v", page)
	}
	page = feed{}
	parse(call("editor", "GET", "/publications?author=author", "", 200), &page)
	if len(page.Publications) != 1 || page.Publications[0].Author != "author" {
		t.Fatalf("of one author: %+v", page)
	}
	call("editor", "GET", "/publications?before=x", "", 400)
	call("editor", "GET", "/publications/x", "", 404)
}
