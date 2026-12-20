package store

import (
	"context"
	"encoding/binary"
	"errors"
	"slices"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/evyz/litematic-ai/services/api/internal/edit"
	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/plan"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

// ErrGroupMoved means that the user has seen the build in another place.
var ErrGroupMoved = errors.New("somebody has just moved this build, try again")

var ErrOutside = errors.New("this place is outside of the world")

type MapGroup struct {
	MapID     string    `gorm:"primaryKey" json:"-"`
	Number    int       `gorm:"primaryKey;autoIncrement:false" json:"-"`
	GroupID   string    `gorm:"primaryKey" json:"id"`
	Removed   bool      `json:"-"`
	Name      string    `json:"name"`
	Layer     int       `json:"layer"`
	Placement string    `json:"placement"`
	X         int       `json:"x"`
	Y         int       `json:"y"`
	Z         int       `json:"z"`
	SX        int       `gorm:"column:sx" json:"sx"`
	SY        int       `gorm:"column:sy" json:"sy"`
	SZ        int       `gorm:"column:sz" json:"sz"`
	Blocks    []byte    `json:"-"`
	Covered   []covered `gorm:"serializer:json" json:"-"`
}

type covered struct {
	X, Y, Z int
	NBT     []byte
}

// cell is one block of a group. If groups overlap, all of them know the same block under this place.
type cell struct{ id, under uint16 }

type group struct {
	MapGroup
	cells map[world.Pos]cell // from the corner
	dirty bool
}

func (g *group) local(p world.Pos) world.Pos {
	return world.Pos{X: p.X - g.X, Y: p.Y - g.Y, Z: p.Z - g.Z}
}

func (g *group) global(p world.Pos) world.Pos {
	return world.Pos{X: p.X + g.X, Y: p.Y + g.Y, Z: p.Z + g.Z}
}

func (g *group) area() area {
	return area{world.Pos{X: g.X, Y: g.Y, Z: g.Z}, world.Pos{X: g.X + g.SX - 1, Y: g.Y + g.SY - 1, Z: g.Z + g.SZ - 1}}
}

func parseGroup(row MapGroup) *group {
	g := &group{MapGroup: row, cells: make(map[world.Pos]cell, len(row.Blocks)/10)}
	for b := row.Blocks; len(b) >= 10; b = b[10:] {
		u := func(i int) uint16 { return binary.LittleEndian.Uint16(b[2*i:]) }
		g.cells[world.Pos{X: int(u(0)), Y: int(u(1)), Z: int(u(2))}] = cell{u(3), u(4)}
	}
	return g
}

func (g *group) pack() {
	g.Blocks = make([]byte, 0, len(g.cells)*10)
	for _, p := range sortedPositions(g.cells) { // neighbours together are compressed better
		c := g.cells[p]
		for _, v := range []uint16{uint16(p.X), uint16(p.Y), uint16(p.Z), c.id, c.under} {
			g.Blocks = binary.LittleEndian.AppendUint16(g.Blocks, v)
		}
	}
}

func sortedPositions[V any](m map[world.Pos]V) []world.Pos {
	out := make([]world.Pos, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b world.Pos) int {
		if a.Y != b.Y {
			return a.Y - b.Y
		}
		if a.Z != b.Z {
			return a.Z - b.Z
		}
		return a.X - b.X
	})
	return out
}

// currentGroups is a query for the groups that are on the map now.
func currentGroups(db *gorm.DB, mapID string) *gorm.DB {
	return db.Table(`(select distinct on (group_id) * from map_groups
		where map_id = ? and number <= (select edit_number from maps where id = ?)
		order by group_id, number desc) as g`, mapID, mapID).Where("not removed")
}

// Groups returns builds that can be moved, without their blocks.
func (s *Store) Groups(ctx context.Context, mapID string) ([]MapGroup, error) {
	groups := []MapGroup{}
	err := currentGroups(s.db.WithContext(ctx), mapID).Omit("blocks", "covered").Order("layer, group_id").Find(&groups).Error
	return groups, err
}

// GroupAt returns the group that owns the visible block at this position.
func (s *Store) GroupAt(ctx context.Context, mapID string, p world.Pos) (MapGroup, error) {
	var rows []MapGroup
	err := currentGroups(s.db.WithContext(ctx), mapID).Scopes(touching(area{p, p})).Order("layer desc").Find(&rows).Error
	if err != nil {
		return MapGroup{}, err
	}
	for _, row := range rows {
		g := parseGroup(row)
		if _, ok := g.cells[g.local(p)]; ok {
			return row, nil
		}
	}
	return MapGroup{}, ErrNotFound
}

// GroupBlocks returns the build as it is now, with everything that users have changed in it.
func (s *Store) GroupBlocks(ctx context.Context, userID int64, mapID, groupID string) (*plan.Blueprint, error) {
	db := s.db.WithContext(ctx)
	if _, err := findMap(db.Select("maps.id"), userID, mapID); err != nil {
		return nil, err
	}
	row, err := findGroup(db, mapID, groupID)
	if err != nil {
		return nil, err
	}
	// After the group: the palette only grows, so it has all blocks of the group.
	m, err := findMap(db, userID, mapID)
	if err != nil {
		return nil, err
	}
	return parseGroup(row).blueprint(m.Palette)
}

func findGroup(db *gorm.DB, mapID, groupID string) (MapGroup, error) {
	var row MapGroup
	if _, err := uuid.Parse(groupID); err != nil {
		return row, ErrNotFound
	}
	err := currentGroups(db, mapID).Where("group_id = ?", groupID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrNotFound
	}
	return row, err
}

func (g *group) blueprint(palette []string) (*plan.Blueprint, error) {
	out := &plan.Blueprint{
		Size:   world.Pos{X: g.SX, Y: g.SY, Z: g.SZ},
		Blocks: make(map[world.Pos]litematic.Block, len(g.cells)),
	}
	for p, c := range g.cells {
		if int(c.id) >= len(palette) {
			return nil, errors.New("group refers outside the palette")
		}
		block, err := litematic.ParseBlock(palette[c.id])
		if err != nil {
			return nil, err
		}
		out.Blocks[p] = block
	}
	return out, nil
}

// MoveGroup puts the corner of a group to another place and turns it clockwise by 90 degrees the
// given number of times. What was under it comes back. The moved group is on top of others.
func (s *Store) MoveGroup(ctx context.Context, userID int64, mapID, groupID, placement string, at world.Pos, rotation int) (Change, error) {
	return s.changeGroup(ctx, userID, mapID, groupID, placement, "move", func(sc *scene, g *group) error {
		rotation &= 3
		if rotation == 0 && at == (world.Pos{X: g.X, Y: g.Y, Z: g.Z}) {
			return nil
		}
		moved := *g
		if rotation != 0 {
			blueprint, err := g.blueprint(sc.palette.Keys)
			if err != nil {
				return err
			}
			blueprint = blueprint.Rotate(rotation)
			moved.SX, moved.SZ = blueprint.Size.X, blueprint.Size.Z
			moved.cells = make(map[world.Pos]cell, len(g.cells))
			for _, p := range sortedPositions(blueprint.Blocks) {
				id, err := sc.palette.ID(blueprint.Blocks[p].Key())
				if err != nil {
					return err
				}
				moved.cells[p] = cell{id: id}
			}
		}
		moved.X, moved.Y, moved.Z = at.X, at.Y, at.Z
		to := moved.area()
		op, err := edit.Area(to.lo, to.hi)
		if err != nil {
			return ErrOutside
		}
		lo, hi := op.Chunks()
		if err := checkGrowth(sc.tx, mapID, lo, hi); err != nil {
			return err
		}
		sc.request.To = [3]int{at.X, at.Y, at.Z}
		if err := sc.load(to); err != nil {
			return err
		}
		sc.takeAway(g)
		sc.putOnTop(&moved)
		return nil
	})
}

// RemoveGroup deletes a build, what was under it comes back.
func (s *Store) RemoveGroup(ctx context.Context, userID int64, mapID, groupID, placement string) (Change, error) {
	return s.changeGroup(ctx, userID, mapID, groupID, placement, "remove", func(sc *scene, g *group) error {
		sc.takeAway(g)
		sc.removed = append(sc.removed, g)
		return nil
	})
}

// Ungroup makes blocks of a group ordinary ones. The map looks the same.
func (s *Store) Ungroup(ctx context.Context, userID int64, mapID, groupID, placement string) (Change, error) {
	return s.changeGroup(ctx, userID, mapID, groupID, placement, "ungroup", func(sc *scene, g *group) error {
		sc.forget(g)
		sc.removed = append(sc.removed, g)
		for p, own := range g.cells {
			for _, other := range sc.groups {
				at := other.local(g.global(p))
				c, ok := other.cells[at]
				if !ok {
					continue
				}
				if other.Layer > g.Layer {
					c.under = own.id
					other.cells[at] = c
				} else {
					// The visible block becomes the ground, so the hidden one has no place any more.
					delete(other.cells, at)
				}
				other.dirty = true
			}
		}
		return nil
	})
}

func (s *Store) changeGroup(
	ctx context.Context, userID int64, mapID, groupID, placement, kind string, change func(*scene, *group) error,
) (Change, error) {
	return s.changeMap(ctx, userID, mapID, func(sc *scene) error {
		row, err := findGroup(sc.tx, mapID, groupID)
		if err != nil {
			return err
		}
		if row.Placement != placement {
			return ErrGroupMoved
		}
		from := [3]int{row.X, row.Y, row.Z}
		sc.request = edit.Request{Type: kind, Name: row.Name, From: from, To: from}
		if err := sc.load(parseGroup(row).area()); err != nil {
			return err
		}
		for _, g := range sc.groups {
			if g.GroupID == groupID {
				return change(sc, g)
			}
		}
		return ErrNotFound
	})
}
