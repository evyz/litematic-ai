package store

import (
	"context"
	"time"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/world"
	"gorm.io/gorm"
)

const (
	testWorldName = "Test world"
	testWorldSize = 50
)

// addTestWorld creates a flat project of grass, one block high, so a new user has where to build.
// Nothing happens if the account has already got it, even if the project was deleted.
func (s *Store) addTestWorld(ctx context.Context, userID int64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec("update users set test_world = true where id = ? and not test_world", userID)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		w := &world.World{
			Palette: []string{litematic.Air, "minecraft:grass_block[snowy=false]"},
			Chunks:  map[world.ChunkPos]*world.Chunk{},
		}
		for x := range testWorldSize {
			for z := range testWorldSize {
				chunk, i := world.Locate(world.Pos{X: x, Z: z})
				if w.Chunks[chunk] == nil {
					w.Chunks[chunk] = new(world.Chunk)
				}
				w.Chunks[chunk][i] = 1
			}
		}
		// Minecraft 1.21.4, format 7: what Litematica writes now.
		source := &litematic.File{DataVersion: 4189, Version: 7, Author: "litematic-ai"}
		file, err := world.Export(w, world.ExportInfo{Name: testWorldName, Source: source, Modified: time.Now()})
		if err != nil {
			return err
		}
		m := Map{UserID: userID, Name: testWorldName, DataVersion: source.DataVersion, Palette: w.Palette}
		return createMap(tx, &m, w, file)
	})
}
