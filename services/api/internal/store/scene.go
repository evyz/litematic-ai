package store

import (
	"cmp"
	"context"
	"slices"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/evyz/litematic-ai/services/api/internal/edit"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

// area is a box, both corners inclusive.
type area struct{ lo, hi world.Pos }

func (a area) contains(p world.Pos) bool {
	return a.lo.X <= p.X && p.X <= a.hi.X && a.lo.Y <= p.Y && p.Y <= a.hi.Y && a.lo.Z <= p.Z && p.Z <= a.hi.Z
}

func touching(a area) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where("x <= ? and x + sx > ? and y <= ? and y + sy > ? and z <= ? and z + sz > ?",
			a.hi.X, a.lo.X, a.hi.Y, a.lo.Y, a.hi.Z, a.lo.Z)
	}
}

// scene is the part of a map that one edit works with. The edit changes it in memory, then save
// writes the difference to the map and to the history.
//
// A place of the map is a pile: the ground and blocks of groups on it. map_chunks has the top of it.
type scene struct {
	tx      *gorm.DB
	mapID   string
	number  int
	request edit.Request
	palette *edit.Palette
	areas   []area

	before, after map[world.ChunkPos]*world.Chunk
	stored        map[world.ChunkPos][]byte
	// The highest group is the last.
	groups  []*group
	removed []*group
	// Contents of chests and so on, visible or under groups. They always belong to the ground.
	contents map[world.Pos]*content
}

type content struct {
	nbt     []byte
	ground  string // name of the block it belongs to
	visible bool   // in map_block_entities, otherwise it is kept by holder
	holder  *group
}

// changeMap locks the map and lets change work with its scene.
func (s *Store) changeMap(ctx context.Context, userID int64, mapID string, change func(*scene) error) (Change, error) {
	var result Change
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		m, err := lockMap(tx, userID, mapID)
		if err != nil {
			return err
		}
		result = Change{Current: m.EditNumber}
		oldPalette := len(m.Palette)
		sc := &scene{
			tx: tx, mapID: mapID, number: m.EditNumber + 1, palette: edit.NewPalette(m.Palette),
			before: map[world.ChunkPos]*world.Chunk{}, after: map[world.ChunkPos]*world.Chunk{},
			stored: map[world.ChunkPos][]byte{}, contents: map[world.Pos]*content{},
		}
		if err := change(sc); err != nil {
			return err
		}
		result.Changed, result.Chunks, result.Applied, err = sc.save(userID, m.EditNumber)
		if err != nil || !result.Applied {
			return err
		}
		result.Current = sc.number
		m.EditNumber, m.Palette = sc.number, sc.palette.Keys
		m.Revision++
		columns := []string{"edit_number", "revision"}
		if len(m.Palette) > oldPalette {
			columns = append(columns, "palette")
		}
		return tx.Model(&m).Select(columns).Updates(&m).Error
	})
	return result, err
}

// load reads one more area. It must be called before anything in this area is changed.
func (sc *scene) load(a area) error {
	sc.areas = append(sc.areas, a)
	lo, _ := world.Locate(a.lo)
	hi, _ := world.Locate(a.hi)
	var rows []MapChunk
	err := sc.tx.Where("map_id = ? and cx between ? and ? and cy between ? and ? and cz between ? and ?",
		sc.mapID, lo.CX, hi.CX, lo.CY, hi.CY, lo.CZ, hi.CZ).Find(&rows).Error
	if err != nil {
		return err
	}
	for _, row := range rows {
		pos := world.ChunkPos{CX: row.CX, CY: row.CY, CZ: row.CZ}
		if sc.before[pos] == nil {
			sc.before[pos], sc.stored[pos] = world.ParseChunk(row.Data), row.Data
		}
	}

	var groups []MapGroup
	if err := currentGroups(sc.tx, sc.mapID).Scopes(touching(a)).Find(&groups).Error; err != nil {
		return err
	}
	for _, row := range groups {
		if !slices.ContainsFunc(sc.groups, func(g *group) bool { return g.GroupID == row.GroupID }) {
			sc.groups = append(sc.groups, parseGroup(row))
		}
	}
	slices.SortFunc(sc.groups, func(a, b *group) int { return cmp.Compare(a.Layer, b.Layer) })

	var entities []MapBlockEntity
	err = sc.tx.Where("map_id = ? and x between ? and ? and y between ? and ? and z between ? and ?",
		sc.mapID, a.lo.X, a.hi.X, a.lo.Y, a.hi.Y, a.lo.Z, a.hi.Z).Find(&entities).Error
	if err != nil {
		return err
	}
	for _, e := range entities {
		p := world.Pos{X: e.X, Y: e.Y, Z: e.Z}
		if sc.contents[p] == nil {
			sc.contents[p] = &content{nbt: e.NBT, ground: sc.palette.Name(sc.ground(p)), visible: true}
		}
	}
	for _, g := range sc.groups {
		for _, c := range g.Covered {
			p := world.Pos{X: c.X, Y: c.Y, Z: c.Z}
			if sc.contents[p] == nil && a.contains(p) {
				sc.contents[p] = &content{nbt: c.NBT, ground: sc.palette.Name(sc.ground(p)), holder: g}
			}
		}
	}
	return nil
}

func (sc *scene) block(p world.Pos) uint16 {
	pos, i := world.Locate(p)
	if c := sc.after[pos]; c != nil {
		return c[i]
	}
	if c := sc.before[pos]; c != nil {
		return c[i]
	}
	return 0
}

func (sc *scene) set(p world.Pos, id uint16) {
	if sc.block(p) == id {
		return
	}
	pos, i := world.Locate(p)
	if sc.after[pos] == nil {
		sc.after[pos] = sc.copyOf(pos)
	}
	sc.after[pos][i] = id
}

func (sc *scene) copyOf(pos world.ChunkPos) *world.Chunk {
	c := &world.Chunk{}
	if old := sc.before[pos]; old != nil {
		*c = *old
	}
	return c
}

// owner returns the highest group with a block at this place.
func (sc *scene) owner(p world.Pos) (*group, cell) {
	for _, g := range slices.Backward(sc.groups) {
		if c, ok := g.cells[g.local(p)]; ok {
			return g, c
		}
	}
	return nil, cell{}
}

// ground returns the block under all groups.
func (sc *scene) ground(p world.Pos) uint16 {
	if g, c := sc.owner(p); g != nil {
		return c.under
	}
	return sc.block(p)
}

func (sc *scene) forget(g *group) {
	sc.groups = slices.DeleteFunc(sc.groups, func(other *group) bool { return other == g })
}

// takeAway removes a group and shows what was under it.
func (sc *scene) takeAway(g *group) {
	sc.forget(g)
	for p, c := range g.cells {
		p = g.global(p)
		if other, visible := sc.owner(p); other != nil {
			sc.set(p, visible.id)
		} else {
			sc.set(p, c.under)
		}
	}
}

// putOnTop places a group above the others. It learns what is under it.
func (sc *scene) putOnTop(g *group) {
	g.Layer, g.Placement, g.dirty = sc.number, uuid.NewString(), true
	for p, c := range g.cells {
		c.under = sc.ground(g.global(p))
		g.cells[p] = c
	}
	for p, c := range g.cells {
		sc.set(g.global(p), c.id)
	}
	sc.groups = append(sc.groups, g)
}

// paint gives blocks that an ordinary edit has changed to the groups they are part of.
func (sc *scene) paint() {
	for _, g := range sc.groups {
		for local := range g.cells {
			p := g.global(local)
			pos, i := world.Locate(p)
			after := sc.after[pos]
			if after == nil {
				continue
			}
			var old uint16
			if before := sc.before[pos]; before != nil {
				old = before[i]
			}
			if after[i] == old {
				continue
			}
			if top, c := sc.owner(p); top == g {
				c.id = after[i]
				g.cells[local] = c
				g.dirty = true
			}
		}
	}
}

// settle decides where contents of chests go: they are lost if the ground is another block now, and
// hidden if something else stands there.
func (sc *scene) settle() (history []MapEditBlockEntity) {
	for _, p := range sortedPositions(sc.contents) {
		c := sc.contents[p]
		lost := sc.palette.Name(sc.ground(p)) != c.ground
		visible := !lost && sc.palette.Name(sc.block(p)) == c.ground
		var holder *group
		if !lost && !visible {
			holder, _ = sc.owner(p)
		}
		if visible != c.visible {
			history = append(history, MapEditBlockEntity{
				MapID: sc.mapID, Number: sc.number, X: p.X, Y: p.Y, Z: p.Z, NBT: c.nbt, Added: visible,
			})
		}
		for _, g := range []*group{c.holder, holder} {
			if g != nil && c.holder != holder {
				g.dirty = true
			}
		}
		c.holder = holder
	}
	for _, g := range sc.groups {
		if !g.dirty {
			continue
		}
		g.Covered = slices.DeleteFunc(append([]covered{}, g.Covered...), func(c covered) bool {
			return sc.contents[world.Pos{X: c.X, Y: c.Y, Z: c.Z}] != nil
		})
		for _, p := range sortedPositions(sc.contents) {
			if c := sc.contents[p]; c.holder == g {
				g.Covered = append(g.Covered, covered{p.X, p.Y, p.Z, c.nbt})
			}
		}
	}
	return history
}

// save writes everything that has changed as one edit. Without changes the history stays as it was.
func (sc *scene) save(userID int64, current int) (changed int, chunks []world.ChunkPos, applied bool, err error) {
	var history []MapEditChunk
	for pos, after := range sc.after {
		before := sc.before[pos]
		if before == nil {
			before = &world.Chunk{}
		}
		n := 0
		for i := range after {
			if after[i] != before[i] {
				n++
			}
		}
		if n == 0 {
			continue
		}
		changed += n
		chunks = append(chunks, pos)
		history = append(history, MapEditChunk{
			MapID: sc.mapID, Number: sc.number, CX: pos.CX, CY: pos.CY, CZ: pos.CZ,
			Before: sc.stored[pos], After: bytesOrNil(after),
		})
	}
	contents := sc.settle()
	var groups []MapGroup
	for _, g := range sc.groups {
		if !g.dirty {
			continue
		}
		if len(g.cells) == 0 {
			sc.removed = append(sc.removed, g)
			continue
		}
		g.Number = sc.number
		g.pack()
		groups = append(groups, g.MapGroup)
	}
	for _, g := range sc.removed {
		row := g.MapGroup
		row.Number, row.Removed, row.Blocks, row.Covered = sc.number, true, []byte{}, []covered{}
		groups = append(groups, row)
	}
	if changed == 0 && len(groups) == 0 {
		return 0, nil, false, nil
	}

	// The undone edits cannot be redone on top of the new one.
	if err := sc.tx.Where("map_id = ? and number > ?", sc.mapID, current).Delete(&MapEdit{}).Error; err != nil {
		return 0, nil, false, err
	}
	row := MapEdit{MapID: sc.mapID, Number: sc.number, UserID: userID, Operation: sc.request, Changed: changed}
	if err := sc.tx.Create(&row).Error; err != nil {
		return 0, nil, false, err
	}
	if len(history) > 0 {
		if err := sc.tx.CreateInBatches(history, 128).Error; err != nil {
			return 0, nil, false, err
		}
	}
	if len(contents) > 0 {
		if err := sc.tx.CreateInBatches(contents, 1000).Error; err != nil {
			return 0, nil, false, err
		}
	}
	if len(groups) > 0 {
		if err := sc.tx.CreateInBatches(groups, 100).Error; err != nil {
			return 0, nil, false, err
		}
	}
	return changed, chunks, true, applyHistory(sc.tx, sc.mapID, redo, current, sc.number)
}

func bytesOrNil(c *world.Chunk) []byte {
	if *c == (world.Chunk{}) {
		return nil
	}
	return c.Bytes()
}

// place makes a group of the blocks that the operation puts on the map.
func (sc *scene) place(name string, op *edit.Operation, blocks map[world.Pos]string) error {
	g := &group{cells: make(map[world.Pos]cell, len(blocks)), MapGroup: MapGroup{
		MapID: sc.mapID, GroupID: uuid.NewString(), Name: name, X: op.Min.X, Y: op.Min.Y, Z: op.Min.Z,
		SX: op.Max.X - op.Min.X + 1, SY: op.Max.Y - op.Min.Y + 1, SZ: op.Max.Z - op.Min.Z + 1,
	}}
	same := true
	for _, p := range sortedPositions(blocks) { // so that new palette entries always get the same numbers
		id, err := sc.palette.ID(blocks[p])
		if err != nil {
			return err
		}
		same = same && sc.block(p) == id
		g.cells[g.local(p)] = cell{id: id}
	}
	if !same { // a build placed twice on the same spot would only hide the first one
		sc.putOnTop(g)
	}
	return nil
}
