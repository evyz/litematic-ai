package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/evyz/litematic-ai/services/api/internal/edit"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

// ErrTooLarge means that the edit would make the build impossible to export.
var ErrTooLarge = errors.New("the build would become too large")

// ErrHistoryChanged means that somebody has changed the map after the user looked at its history.
var ErrHistoryChanged = errors.New("somebody has just changed the project, try again")

const historyLimit = 200

type MapEdit struct {
	MapID     string       `gorm:"primaryKey" json:"-"`
	Number    int          `gorm:"primaryKey;autoIncrement:false" json:"number"`
	UserID    int64        `json:"-"`
	Operation edit.Request `gorm:"serializer:json" json:"operation"`
	Changed   int          `json:"changed"`
	CreatedAt time.Time    `json:"createdAt"`
	Author    string       `gorm:"->" json:"author"`
	Mine      bool         `gorm:"->" json:"mine"`
}

type MapEditChunk struct {
	MapID  string `gorm:"primaryKey"`
	Number int    `gorm:"primaryKey;autoIncrement:false"`
	CX     int    `gorm:"column:cx;primaryKey;autoIncrement:false"`
	CY     int    `gorm:"column:cy;primaryKey;autoIncrement:false"`
	CZ     int    `gorm:"column:cz;primaryKey;autoIncrement:false"`
	Before []byte
	After  []byte
}

type MapEditBlockEntity struct {
	MapID  string `gorm:"primaryKey"`
	Number int    `gorm:"primaryKey;autoIncrement:false"`
	X      int    `gorm:"primaryKey;autoIncrement:false"`
	Y      int    `gorm:"primaryKey;autoIncrement:false"`
	Z      int    `gorm:"primaryKey;autoIncrement:false"`
	NBT    []byte `gorm:"column:nbt"`
	// The edit has brought it back, otherwise the edit has removed it.
	Added bool
}

// Change tells what viewers of the map have to update.
type Change struct {
	// Current is the number of the last applied edit.
	Current int
	// Applied is false if the edit had nothing to do.
	Applied bool
	Changed int
	Chunks  []world.ChunkPos
}

// lockMap makes edits of one map go one after another. NO KEY, here and in walletTx, lets other rows
// refer to the locked one. Otherwise an edit and a new chat could wait for each other forever.
func lockMap(tx *gorm.DB, userID int64, id string) (Map, error) {
	return findMap(tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}), userID, id)
}

// Edits returns the history, newest first. Edits after current are undone.
func (s *Store) Edits(ctx context.Context, userID int64, mapID string) ([]MapEdit, error) {
	edits := []MapEdit{}
	err := s.db.WithContext(ctx).Select("map_edits.*, users.name as author, map_edits.user_id = ? as mine", userID).
		Joins("join users on users.id = map_edits.user_id").Where("map_id = ?", mapID).
		Order("number desc").Limit(historyLimit).Find(&edits).Error
	return edits, err
}

// ApplyEdit changes the blocks and writes the edit to the history. A placed build becomes a group.
// If nothing has changed, the history stays as it was.
func (s *Store) ApplyEdit(ctx context.Context, userID int64, mapID string, request edit.Request, op *edit.Operation) (Change, error) {
	return s.changeMap(ctx, userID, mapID, func(sc *scene) error {
		sc.request = request
		lo, hi := op.Chunks()
		applier := edit.NewApplier(op, sc.palette)
		changesAir, err := applier.ChangesAir()
		if err != nil {
			return err
		}
		if changesAir {
			if err := checkGrowth(sc.tx, mapID, lo, hi); err != nil {
				return err
			}
		}
		if err := sc.load(area{op.Min, op.Max}); err != nil {
			return err
		}
		if placed := op.Placed(); placed != nil {
			return sc.place(request.Name, op, placed)
		}
		for cx := lo.CX; cx <= hi.CX; cx++ {
			for cy := lo.CY; cy <= hi.CY; cy++ {
				for cz := lo.CZ; cz <= hi.CZ; cz++ {
					pos := world.ChunkPos{CX: cx, CY: cy, CZ: cz}
					if sc.before[pos] == nil && !changesAir {
						continue
					}
					c := sc.copyOf(pos)
					n, err := applier.Apply(pos, c)
					if err != nil {
						return err
					}
					if n > 0 {
						sc.after[pos] = c
					}
				}
			}
		}
		sc.paint()
		return nil
	})
}

// checkGrowth keeps the build small enough for the export, which includes the air between blocks.
func checkGrowth(tx *gorm.DB, mapID string, lo, hi world.ChunkPos) error {
	var b struct{ Count, X0, X1, Y0, Y1, Z0, Z1 int }
	err := tx.Model(&MapChunk{}).Where("map_id = ?", mapID).Select(
		`count(*) as count, coalesce(min(cx), 0) as x0, coalesce(max(cx), 0) as x1, coalesce(min(cy), 0) as y0,
		coalesce(max(cy), 0) as y1, coalesce(min(cz), 0) as z0, coalesce(max(cz), 0) as z1`).Scan(&b).Error
	if err != nil || b.Count == 0 {
		return err
	}
	old := sections(b.X0, b.X1, b.Y0, b.Y1, b.Z0, b.Z1)
	grown := sections(min(b.X0, lo.CX), max(b.X1, hi.CX), min(b.Y0, lo.CY), max(b.Y1, hi.CY), min(b.Z0, lo.CZ), max(b.Z1, hi.CZ))
	if grown > old && grown > world.MaxExportVolume/4096 {
		return ErrTooLarge
	}
	return nil
}

// sections uses floats because the product of three sizes may not fit into an integer.
func sections(x0, x1, y0, y1, z0, z1 int) float64 {
	return float64(x1-x0+1) * float64(y1-y0+1) * float64(z1-z0+1)
}

// GoTo undoes or redoes edits, so that the map looks as right after the edit with this number.
// 0 is the imported file. The revision is the one the user has seen: otherwise an undo could also
// take back an edit that somebody else has made a moment ago.
func (s *Store) GoTo(ctx context.Context, userID int64, mapID string, number int, revision int64) (Change, error) {
	var change Change
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		m, err := lockMap(tx, userID, mapID)
		if err != nil {
			return err
		}
		if revision != m.Revision {
			return ErrHistoryChanged
		}
		change = Change{Current: m.EditNumber}
		if number == m.EditNumber {
			return nil
		}
		if number != 0 {
			err := tx.Select("number").Where("map_id = ? and number = ?", mapID, number).Take(&MapEdit{}).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		from, to, dir := m.EditNumber, number, redo
		if number < m.EditNumber {
			from, to, dir = number, m.EditNumber, undo
		}
		if err := applyHistory(tx, mapID, dir, from, to); err != nil {
			return err
		}
		err = tx.Model(&MapEditChunk{}).Distinct("cx", "cy", "cz").
			Where("map_id = ? and number > ? and number <= ?", mapID, from, to).Scan(&change.Chunks).Error
		if err != nil {
			return err
		}
		change.Current, change.Applied = number, true
		return tx.Model(&m).Updates(map[string]any{"edit_number": number, "revision": m.Revision + 1}).Error
	})
	return change, err
}

type direction struct{ data, order, contents string }

var (
	// The oldest of the undone edits knows how a place looked before all of them.
	undo = direction{"before", "asc", "not added"}
	redo = direction{"after", "desc", "added"}
)

// applyHistory writes the saved state of every section and chest touched by the edits (from, to].
// Groups need nothing: their state depends only on the number of the current edit.
func applyHistory(tx *gorm.DB, mapID string, dir direction, from, to int) error {
	args := map[string]any{"map": mapID, "from": from, "to": to}
	state := `with state as (
		select distinct on (cx, cy, cz) cx, cy, cz, ` + dir.data + ` as data from map_edit_chunks
		where map_id = @map and number > @from and number <= @to
		order by cx, cy, cz, number ` + dir.order + `) `
	for _, query := range []string{
		state + `insert into map_chunks (map_id, cx, cy, cz, data)
			select @map, cx, cy, cz, data from state where data is not null
			on conflict (map_id, cx, cz, cy) do update set data = excluded.data`,
		state + `delete from map_chunks c using state s
			where c.map_id = @map and c.cx = s.cx and c.cy = s.cy and c.cz = s.cz and s.data is null`,
		`delete from map_block_entities b using map_edit_block_entities e
			where e.map_id = @map and e.number > @from and e.number <= @to
			and b.map_id = e.map_id and b.x = e.x and b.y = e.y and b.z = e.z`,
		`insert into map_block_entities (map_id, x, y, z, nbt)
			select @map, x, y, z, nbt from (
				select distinct on (x, y, z) x, y, z, nbt, added from map_edit_block_entities
				where map_id = @map and number > @from and number <= @to order by x, y, z, number ` + dir.order + `
			) e where ` + dir.contents,
	} {
		if err := tx.Exec(query, args).Error; err != nil {
			return err
		}
	}
	return nil
}
