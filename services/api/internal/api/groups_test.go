package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/edit"
	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
	"github.com/evyz/litematic-ai/services/api/internal/store"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

const air = "minecraft:air"

// model is a map written in the simplest way: the ground and whole groups on it. The real one keeps
// only the visible blocks and what each group covers, and has to look the same after any edits.
type model struct {
	ground map[world.Pos]string
	groups []modelGroup // the highest is the last
	chests map[world.Pos]string
}

type modelGroup struct {
	id     string
	at     world.Pos
	sx, sz int
	cells  map[world.Pos]string
}

func (m model) clone() model {
	out := model{maps.Clone(m.ground), nil, maps.Clone(m.chests)}
	for _, g := range m.groups {
		g.cells = maps.Clone(g.cells)
		out.groups = append(out.groups, g)
	}
	return out
}

func add(a, b world.Pos) world.Pos { return world.Pos{X: a.X + b.X, Y: a.Y + b.Y, Z: a.Z + b.Z} }
func sub(a, b world.Pos) world.Pos { return world.Pos{X: a.X - b.X, Y: a.Y - b.Y, Z: a.Z - b.Z} }

func orAir(key string) string {
	if key == "" {
		return air
	}
	return key
}

func (m model) top(p world.Pos) string {
	for i := len(m.groups) - 1; i >= 0; i-- {
		if key, ok := m.groups[i].cells[sub(p, m.groups[i].at)]; ok {
			return key
		}
	}
	return orAir(m.ground[p])
}

func blockName(key string) string { name, _, _ := strings.Cut(key, "["); return name }

func (m *model) setGround(p world.Pos, key string) {
	if blockName(orAir(m.ground[p])) != blockName(key) {
		delete(m.chests, p)
	}
	m.ground[p] = key
}

func (m *model) paint(p world.Pos, key string) {
	for i := len(m.groups) - 1; i >= 0; i-- {
		at := sub(p, m.groups[i].at)
		if _, ok := m.groups[i].cells[at]; ok {
			m.groups[i].cells[at] = key
			return
		}
	}
	m.setGround(p, key)
}

// visible returns all blocks except air and all chests with contents that can be seen.
func (m model) visible() (blocks, chests map[world.Pos]string) {
	blocks, chests = map[world.Pos]string{}, map[world.Pos]string{}
	for p := range m.ground {
		blocks[p] = m.top(p)
	}
	for _, g := range m.groups {
		for p := range g.cells {
			blocks[add(g.at, p)] = m.top(add(g.at, p))
		}
	}
	maps.DeleteFunc(blocks, func(_ world.Pos, key string) bool { return key == air })
	for p, contents := range m.chests {
		if blockName(m.top(p)) == blockName(m.ground[p]) {
			chests[p] = contents
		}
	}
	return blocks, chests
}

func savedMap(t *testing.T, db *sql.DB, project string) (blocks, chests map[world.Pos]string) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var raw []byte
	must(db.QueryRow("select palette from maps where id = $1", project).Scan(&raw))
	var palette []string
	must(json.Unmarshal(raw, &palette))
	blocks, chests = map[world.Pos]string{}, map[world.Pos]string{}
	rows, err := db.Query("select cx, cy, cz, data from map_chunks where map_id = $1", project)
	must(err)
	defer rows.Close()
	for rows.Next() {
		var c world.ChunkPos
		var data []byte
		must(rows.Scan(&c.CX, &c.CY, &c.CZ, &data))
		for i, id := range world.ParseChunk(data) {
			if id != 0 {
				blocks[world.Pos{X: c.CX<<4 + i&15, Y: c.CY<<4 + i>>8, Z: c.CZ<<4 + i>>4&15}] = palette[id]
			}
		}
	}
	must(rows.Err())
	entities, err := db.Query("select x, y, z, nbt from map_block_entities where map_id = $1", project)
	must(err)
	defer entities.Close()
	for entities.Next() {
		var p world.Pos
		var nbt []byte
		must(entities.Scan(&p.X, &p.Y, &p.Z, &nbt))
		chests[p] = string(nbt)
	}
	must(entities.Err())
	return blocks, chests
}

func TestGroupsModelPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, db := testStore(t, ctx)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	token, err := s.CreateSession(ctx, uuid.NewString(), "owner", "")
	must(err)
	session, err := s.SessionByToken(ctx, token)
	must(err)
	user := session.UserID
	keys := []string{
		"minecraft:stone", "minecraft:dirt", air,
		"minecraft:chest[facing=north]", "minecraft:chest[facing=east]", "minecraft:oak_log[axis=x]",
	}
	turned := map[string]string{
		"minecraft:chest[facing=north]": "minecraft:chest[facing=east]", "minecraft:chest[facing=east]": "minecraft:chest[facing=south]",
		"minecraft:chest[facing=south]": "minecraft:chest[facing=west]", "minecraft:chest[facing=west]": "minecraft:chest[facing=north]",
		"minecraft:oak_log[axis=x]": "minecraft:oak_log[axis=z]", "minecraft:oak_log[axis=z]": "minecraft:oak_log[axis=x]",
	}
	counts := map[string]int{}
	for seed := range uint64(6) {
		random := rand.New(rand.NewPCG(seed, 1))
		// Everything happens around a corner of four sections, so builds overlap often.
		place := func() world.Pos {
			return world.Pos{X: 11 + random.IntN(8), Y: random.IntN(3), Z: -3 + random.IntN(5)}
		}
		now := model{ground: map[world.Pos]string{}, chests: map[world.Pos]string{}}
		var project string
		palette, _ := json.Marshal([]string{air, "minecraft:stone", "minecraft:chest[facing=north]"})
		must(db.QueryRow("insert into maps (user_id, name, data_version, palette) values ($1, 'castle', 1, $2) returning id",
			user, string(palette)).Scan(&project))
		chunks := map[world.ChunkPos]*world.Chunk{}
		for x := 8; x < 24; x++ {
			for z := -6; z < 6; z++ {
				p := world.Pos{X: x, Z: z}
				id := uint16(1)
				now.ground[p] = "minecraft:stone"
				if (x+z)%3 == 0 {
					id = 2
					now.ground[p], now.chests[p] = "minecraft:chest[facing=north]", fmt.Sprint("apples at ", x, z)
					_, err := db.Exec("insert into map_block_entities values ($1, $2, 0, $3, $4)", project, x, z, []byte(now.chests[p]))
					must(err)
				}
				pos, i := world.Locate(p)
				if chunks[pos] == nil {
					chunks[pos] = &world.Chunk{}
				}
				chunks[pos][i] = id
			}
		}
		for pos, c := range chunks {
			_, err := db.Exec("insert into map_chunks values ($1, $2, $3, $4, $5)", project, pos.CX, pos.CY, pos.CZ, c.Bytes())
			must(err)
		}
		history := []model{now.clone()}
		current := 0

		for step := range 120 {
			now = history[current].clone()
			saved, err := s.Groups(ctx, project)
			must(err)
			placements := map[string]string{}
			for _, g := range saved {
				placements[g.GroupID] = g.Placement
			}
			var change store.Change
			want := true // the edit is expected to get into the history
			kind := []string{"place", "fill", "fill", "replace", "place", "move", "move", "ungroup", "remove", "goto"}[random.IntN(10)]
			if len(now.groups) == 0 && kind != "goto" && kind != "fill" {
				kind = "place"
			}
			var picked int
			if len(now.groups) > 0 {
				picked = random.IntN(len(now.groups))
			}
			switch kind {
			case "place":
				size, at := world.Pos{X: 1 + random.IntN(5), Y: 1 + random.IntN(2), Z: 1 + random.IntN(4)}, place()
				blocks, cells := map[world.Pos]litematic.Block{}, map[world.Pos]string{}
				for x := range size.X {
					for y := range size.Y {
						for z := range size.Z {
							if random.IntN(4) == 0 {
								continue
							}
							p, key := world.Pos{X: x, Y: y, Z: z}, keys[random.IntN(len(keys))]
							cells[p] = key
							blocks[p], err = litematic.ParseBlock(key)
							must(err)
						}
					}
				}
				want = false
				for p, key := range cells {
					want = want || now.top(add(at, p)) != key
				}
				request, op, err := edit.Place("build", at, size, blocks)
				must(err)
				change, err = s.ApplyEdit(ctx, user, project, request, op)
				must(err)
				if want {
					after, err := s.Groups(ctx, project)
					must(err)
					if len(after) != len(saved)+1 {
						t.Fatalf("%d groups after placing, %d before", len(after), len(saved))
					}
					now.groups = append(now.groups, modelGroup{after[len(after)-1].GroupID, at, size.X, size.Z, cells})
				}
			case "fill", "replace":
				a, b := place(), place()
				if kind == "fill" {
					b = add(a, world.Pos{X: random.IntN(3), Y: random.IntN(2), Z: random.IntN(2)})
				}
				key := keys[random.IntN(len(keys))]
				request := edit.Request{Type: kind, From: [3]int{a.X, a.Y, a.Z}, To: [3]int{b.X, b.Y, b.Z}, Block: key}
				if kind == "replace" {
					request.Block, request.Rules = "", []edit.Rule{{From: "stone", To: key}}
				}
				op, err := request.Compile()
				must(err)
				want = false
				for x := op.Min.X; x <= op.Max.X; x++ {
					for y := op.Min.Y; y <= op.Max.Y; y++ {
						for z := op.Min.Z; z <= op.Max.Z; z++ {
							p := world.Pos{X: x, Y: y, Z: z}
							if old := now.top(p); old != key && (kind == "fill" || old == "minecraft:stone") {
								now.paint(p, key)
								want = true
							}
						}
					}
				}
				change, err = s.ApplyEdit(ctx, user, project, request, op)
				must(err)
			case "move":
				g, at, turns := now.groups[picked], place(), random.IntN(5)-1
				if random.IntN(4) == 0 {
					at = g.at
				}
				want = at != g.at || turns&3 != 0
				change, err = s.MoveGroup(ctx, user, project, g.id, placements[g.id], at, turns)
				must(err)
				if want {
					now.groups = append(now.groups[:picked:picked], now.groups[picked+1:]...)
					g.at = at
					for range turns & 3 {
						cells := map[world.Pos]string{}
						for p, key := range g.cells {
							if next, ok := turned[key]; ok {
								key = next
							}
							cells[world.Pos{X: g.sz - 1 - p.Z, Y: p.Y, Z: p.X}] = key
						}
						g.cells, g.sx, g.sz = cells, g.sz, g.sx
					}
					now.groups = append(now.groups, g)
				}
			case "ungroup":
				g := now.groups[picked]
				change, err = s.Ungroup(ctx, user, project, g.id, placements[g.id])
				must(err)
				rest := []modelGroup{}
				for i, other := range now.groups {
					if i < picked {
						for p := range g.cells {
							delete(other.cells, sub(add(g.at, p), other.at))
						}
					}
					if i != picked && len(other.cells) > 0 {
						rest = append(rest, other)
					}
				}
				now.groups = rest
				for p, key := range g.cells {
					now.setGround(add(g.at, p), key)
				}
			case "remove":
				g := now.groups[picked]
				change, err = s.RemoveGroup(ctx, user, project, g.id, placements[g.id])
				must(err)
				now.groups = append(now.groups[:picked:picked], now.groups[picked+1:]...)
			case "goto":
				// Usually not far, otherwise there would never be many builds on top of each other.
				to := min(max(current-2+random.IntN(4), 0), len(history)-1)
				if random.IntN(6) == 0 {
					to = random.IntN(len(history))
				}
				var revision int64
				must(db.QueryRow("select revision from maps where id = $1", project).Scan(&revision))
				change, err = s.GoTo(ctx, user, project, to, revision)
				must(err)
				want, current = false, to
				now = history[to]
			}
			if want {
				history = append(history[:current+1], now.clone())
				current++
				counts[kind]++
			}
			where := fmt.Sprintf("seed %d, step %d, %s", seed, step, kind)
			if change.Current != current || kind != "goto" && change.Applied != want {
				t.Fatalf("%s: got edit %d, applied %v, want %d, %v", where, change.Current, change.Applied, current, want)
			}

			wantBlocks, wantChests := now.visible()
			blocks, chests := savedMap(t, db, project)
			if !maps.Equal(blocks, wantBlocks) {
				for p, key := range wantBlocks {
					if blocks[p] != key {
						t.Errorf("%v is %q, want %q", p, blocks[p], key)
					}
				}
				t.Fatalf("%s: blocks differ, %d saved, want %d", where, len(blocks), len(wantBlocks))
			}
			if !maps.Equal(chests, wantChests) {
				t.Fatalf("%s: chests are\n%v, want\n%v", where, chests, wantChests)
			}
			groups, err := s.Groups(ctx, project)
			must(err)
			if len(groups) != len(now.groups) {
				t.Fatalf("%s: %d groups, want %d", where, len(groups), len(now.groups))
			}
			for i, g := range groups {
				if m := now.groups[i]; g.GroupID != m.id || (world.Pos{X: g.X, Y: g.Y, Z: g.Z}) != m.at || g.SX != m.sx || g.SZ != m.sz {
					t.Fatalf("%s: group %+v, want %+v", where, g, m)
				}
			}
			for p := range wantBlocks {
				var owner string
				for _, g := range now.groups {
					if _, ok := g.cells[sub(p, g.at)]; ok {
						owner = g.id
					}
				}
				if got, err := s.GroupAt(ctx, project, p); got.GroupID != owner {
					t.Fatalf("%s: %v belongs to %q, want %q, %v", where, p, got.GroupID, owner, err)
				}
				break // one random block is enough
			}
		}
	}
	t.Logf("edits: %v", counts)
}

func TestGroupsPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	for _, name := range []string{"owner", "editor", "stranger"} {
		token, err := s.CreateSession(ctx, uuid.NewString(), name, "")
		must(err)
		tokens[name] = token
	}
	_, err := db.Exec("update users set balance = 100000")
	must(err)
	call := func(who, method, path, body string, want int, out any) {
		t.Helper()
		r := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+tokens[who])
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %s %s: got %d, want %d: %s", who, method, path, w.Code, want, w.Body)
		}
		if out != nil {
			must(json.Unmarshal(w.Body.Bytes(), out))
		}
	}
	var project, other, request string
	for _, id := range []*string{&project, &other} {
		must(db.QueryRow(`insert into maps (user_id, name, data_version, palette)
			select id, 'castle', 1, '["minecraft:air"]' from users where name = 'owner' returning id`).Scan(id))
	}
	_, err = db.Exec("insert into map_members select $1, id from users where name = 'editor'", project)
	must(err)
	path := "/maps/" + project
	call("owner", "POST", path+"/chats", `{"prompt":"cube"}`, 201, nil)
	must(db.QueryRow("select id from generations").Scan(&request))
	must(finish(ctx, s, request))
	call("owner", "POST", path+"/place", fmt.Sprintf(`{"generation":%q,"at":[0,0,0]}`, request), 200, nil)

	var groups []store.MapGroup
	call("editor", "GET", path+"/groups", "", 200, &groups)
	var at store.MapGroup
	call("editor", "GET", path+"/groups/at?x=2&y=2&z=2", "", 200, &at)
	if len(groups) != 1 || at.GroupID != groups[0].GroupID || at.Placement != groups[0].Placement || at.Name != "Cube" || at.SX != 3 {
		t.Fatalf("groups %+v, clicked %+v", groups, at)
	}
	call("editor", "GET", path+"/groups/at?x=3&y=2&z=2", "", 404, nil)
	call("editor", "GET", path+"/groups/at?x=a&y=2&z=2", "", 400, nil)
	group := path + "/groups/" + at.GroupID
	var blocks struct{ Blocks []int }
	call("editor", "POST", path+"/edits", `{"type":"fill","from":[0,0,0],"to":[0,0,0],"block":"air"}`, 200, nil)
	// A ground block far from the build: the size of an export tells where the build is.
	call("editor", "POST", path+"/edits", `{"type":"fill","from":[20,0,0],"to":[20,0,0],"block":"stone"}`, 200, nil)
	house, err := os.ReadFile("../../../../mocks/Ivys_Starter_House-from-abfielder.litematic")
	must(err)
	_, err = db.Exec("insert into map_versions (map_id, number, kind, file, created_at) values ($1, 1, 'import', $2, now())", project, house)
	must(err)
	exported := func(where string, width, length, blocks int) {
		t.Helper()
		var v store.Version
		call("owner", "POST", path+"/versions", "", 201, &v)
		r := httptest.NewRequest("GET", fmt.Sprintf("/api%s/versions/%d/file", path, v.Number), nil)
		r.Header.Set("Authorization", "Bearer "+tokens["owner"])
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, r)
		file, err := litematic.Decode(res.Body.Bytes())
		must(err)
		w, err := world.Build(file)
		must(err)
		if x, _, z, n := w.Size(); x != width || z != length || n != blocks {
			t.Fatalf("export %s: %d x %d, %d blocks, want %d x %d, %d", where, x, z, n, width, length, blocks)
		}
	}
	// The cube is 3 x 3 x 3 without one block, the stone is at x 20.
	exported("after placing", 21, 3, 27)
	call("editor", "GET", group+"/blocks?rotation=1", "", 200, &blocks)
	if len(blocks.Blocks) != 26*4 {
		t.Fatalf("%d blocks", len(blocks.Blocks)/4)
	}

	// Nobody else can reach it, also through their own project.
	placed := fmt.Sprintf(`{"placement":%q,"at":[40,0,0],"rotation":1}`, at.Placement)
	for _, action := range []string{"move", "ungroup", "remove"} {
		call("stranger", "POST", group+"/"+action, placed, 404, nil)
		call("owner", "POST", "/maps/"+other+"/groups/"+at.GroupID+"/"+action, placed, 404, nil)
		call("owner", "POST", path+"/groups/x/"+action, placed, 404, nil)
	}
	for _, p := range []string{path + "/groups", path + "/groups/at?x=2&y=2&z=2", group + "/blocks"} {
		call("stranger", "GET", p, "", 404, nil)
	}
	call("owner", "GET", "/maps/"+other+"/groups/"+at.GroupID+"/blocks", "", 404, nil)

	// Both hold the build, the first one to drop it wins.
	call("owner", "POST", group+"/move", fmt.Sprintf(`{"placement":%q,"at":[2000000000,0,0]}`, at.Placement), 422, nil)
	call("editor", "POST", group+"/move", placed, 200, nil)
	exported("after moving", 23, 3, 27)
	for _, action := range []string{"move", "ungroup", "remove"} {
		call("owner", "POST", group+"/"+action, placed, 409, nil)
	}
	// The same after an undo and another move with the same number in the history.
	var moved store.MapGroup
	call("owner", "GET", path+"/groups/at?x=41&y=1&z=1", "", 200, &moved)
	var h struct {
		Current  int
		Revision int64
		Edits    []struct{ Operation edit.Request }
	}
	call("editor", "GET", path+"/edits", "", 200, &h)
	if op := h.Edits[0].Operation; op.Type != "move" || op.Name != "Cube" || op.To != [3]int{40, 0, 0} {
		t.Fatalf("history: %+v", op)
	}
	call("editor", "POST", path+"/edits/goto", fmt.Sprintf(`{"number":%d,"revision":%d}`, h.Current-1, h.Revision), 200, nil)
	exported("after the undo", 21, 3, 27)
	call("editor", "POST", group+"/move", fmt.Sprintf(`{"placement":%q,"at":[0,0,60]}`, at.Placement), 200, nil)
	call("owner", "POST", group+"/remove", fmt.Sprintf(`{"placement":%q}`, moved.Placement), 409, nil)

	call("owner", "GET", path+"/groups", "", 200, &groups)
	call("owner", "POST", group+"/ungroup", fmt.Sprintf(`{"placement":%q}`, groups[0].Placement), 200, nil)
	call("owner", "GET", path+"/groups", "", 200, &groups)
	if len(groups) != 0 {
		t.Fatalf("after ungrouping: %+v", groups)
	}
	// Moved to z 60, then ungrouped: the blocks stay where they are.
	exported("after ungrouping", 21, 63, 27)
	call("owner", "POST", group+"/move", placed, 404, nil)
	call("owner", "DELETE", path, "", 204, nil)
	var rows int
	must(db.QueryRow("select count(*) from map_groups").Scan(&rows))
	if rows != 0 {
		t.Fatalf("%d rows left after deleting the project", rows)
	}
}
