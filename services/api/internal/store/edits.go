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
}

// Change tells what viewers of the map have to update.
type Change struct {
	// Current is the number of the last applied edit.
	Current int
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

// ApplyEdit changes the blocks and writes the edit to the history.
// If nothing has changed, the history stays as it was.
func (s *Store) ApplyEdit(ctx context.Context, userID int64, mapID string, request edit.Request, op *edit.Operation) (Change, error) {
	var change Change
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		m, err := lockMap(tx, userID, mapID)
		if err != nil {
			return err
		}
		change = Change{Current: m.EditNumber}
		number := m.EditNumber + 1
		oldPalette := len(m.Palette)
		palette := edit.NewPalette(m.Palette)
		applier := edit.NewApplier(op, palette)

		lo, hi := op.Chunks()
		inside := tx.Where("map_id = ? and cx between ? and ? and cy between ? and ? and cz between ? and ?",
			mapID, lo.CX, hi.CX, lo.CY, hi.CY, lo.CZ, hi.CZ)
		var rows []MapChunk
		if err := inside.Find(&rows).Error; err != nil {
			return err
		}
		positions := make([]world.ChunkPos, 0, len(rows))
		stored := make(map[world.ChunkPos][]byte, len(rows))
		for _, row := range rows {
			pos := world.ChunkPos{CX: row.CX, CY: row.CY, CZ: row.CZ}
			positions = append(positions, pos)
			stored[pos] = row.Data
		}

		changesAir, err := applier.ChangesAir()
		if err != nil {
			return err
		}
		if changesAir {
			if err := checkGrowth(tx, mapID, lo, hi); err != nil {
				return err
			}
			for cx := lo.CX; cx <= hi.CX; cx++ {
				for cy := lo.CY; cy <= hi.CY; cy++ {
					for cz := lo.CZ; cz <= hi.CZ; cz++ {
						if pos := (world.ChunkPos{CX: cx, CY: cy, CZ: cz}); stored[pos] == nil {
							positions = append(positions, pos)
						}
					}
				}
			}
		}

		var history []MapEditChunk
		before, after := map[world.ChunkPos]*world.Chunk{}, map[world.ChunkPos]*world.Chunk{}
		for _, pos := range positions {
			old := world.ParseChunk(stored[pos])
			c := *old
			n, err := applier.Apply(pos, &c)
			if err != nil {
				return err
			}
			if n == 0 {
				continue
			}
			change.Changed += n
			change.Chunks = append(change.Chunks, pos)
			before[pos], after[pos] = old, &c
			history = append(history, MapEditChunk{
				MapID: mapID, Number: number, CX: pos.CX, CY: pos.CY, CZ: pos.CZ,
				Before: stored[pos], After: bytesOrNil(&c),
			})
		}
		if change.Changed == 0 {
			return nil
		}

		// The undone edits cannot be redone on top of the new one.
		if err := tx.Where("map_id = ? and number > ?", mapID, m.EditNumber).Delete(&MapEdit{}).Error; err != nil {
			return err
		}
		row := MapEdit{MapID: mapID, Number: number, UserID: userID, Operation: request, Changed: change.Changed}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if err := tx.CreateInBatches(history, 128).Error; err != nil {
			return err
		}
		if err := removeBlockEntities(tx, op, mapID, number, palette, before, after); err != nil {
			return err
		}
		if err := applyHistory(tx, mapID, redo, m.EditNumber, number); err != nil {
			return err
		}

		change.Current = number
		m.EditNumber, m.Palette = number, palette.Keys
		m.Revision++
		columns := []string{"edit_number", "revision"}
		if len(palette.Keys) > oldPalette {
			columns = append(columns, "palette")
		}
		return tx.Model(&m).Select(columns).Updates(&m).Error
	})
	return change, err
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

// removeBlockEntities remembers the data of blocks that became something else.
// A chest that was only turned around keeps its contents.
func removeBlockEntities(
	tx *gorm.DB, op *edit.Operation, mapID string, number int, palette *edit.Palette,
	before, after map[world.ChunkPos]*world.Chunk,
) error {
	var rows []MapBlockEntity
	err := tx.Where("map_id = ? and x between ? and ? and y between ? and ? and z between ? and ?",
		mapID, op.Min.X, op.Max.X, op.Min.Y, op.Max.Y, op.Min.Z, op.Max.Z).Find(&rows).Error
	if err != nil {
		return err
	}
	var removed []MapEditBlockEntity
	for _, row := range rows {
		pos, i := world.Locate(world.Pos{X: row.X, Y: row.Y, Z: row.Z})
		if before[pos] == nil || palette.Name(before[pos][i]) == palette.Name(after[pos][i]) {
			continue
		}
		removed = append(removed, MapEditBlockEntity{mapID, number, row.X, row.Y, row.Z, row.NBT})
	}
	if len(removed) == 0 {
		return nil
	}
	return tx.CreateInBatches(removed, 1000).Error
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
		change.Current = number
		return tx.Model(&m).Updates(map[string]any{"edit_number": number, "revision": m.Revision + 1}).Error
	})
	return change, err
}

type direction struct{ data, order, blockEntities string }

var (
	// The oldest of the undone edits knows how a section looked before all of them.
	undo = direction{"before", "asc", `
		insert into map_block_entities (map_id, x, y, z, nbt)
		select map_id, x, y, z, nbt from map_edit_block_entities
		where map_id = @map and number > @from and number <= @to`}
	redo = direction{"after", "desc", `
		delete from map_block_entities b using map_edit_block_entities e
		where e.map_id = @map and e.number > @from and e.number <= @to
		and b.map_id = e.map_id and b.x = e.x and b.y = e.y and b.z = e.z`}
)

// applyHistory writes the saved state of every section touched by the edits (from, to].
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
		dir.blockEntities,
	} {
		if err := tx.Exec(query, args).Error; err != nil {
			return err
		}
	}
	return nil
}

func bytesOrNil(c *world.Chunk) []byte {
	if *c == (world.Chunk{}) {
		return nil
	}
	return c.Bytes()
}
