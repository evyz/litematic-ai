package world

import (
	"bytes"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/nbt"
)

// Export and import again: every sample must come back with the same blocks in the same places.
func TestExportRoundTrip(t *testing.T) {
	paths, _ := filepath.Glob(filepath.Join(mocks, "*.litematic"))
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			source, w := load(t, path)
			data, err := Export(w, ExportInfo{Name: "Café 🌳", Source: source, Modified: time.Now()})
			if err != nil {
				t.Fatal(err)
			}
			file, err := litematic.Decode(data)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Build(file)
			if err != nil {
				t.Fatal(err)
			}
			if file.TotalBlocks != source.TotalBlocks || file.DataVersion != source.DataVersion ||
				file.Version != source.Version || file.Author != source.Author {
				t.Errorf("header changed: %d blocks, data version %d, version %d, author %q",
					file.TotalBlocks, file.DataVersion, file.Version, file.Author)
			}
			if len(got.Chunks) != len(w.Chunks) {
				t.Fatalf("got %d sections, want %d", len(got.Chunks), len(w.Chunks))
			}
			for pos, c := range w.Chunks {
				for i, id := range c {
					if a, b := w.Palette[id], got.Palette[got.Chunks[pos][i]]; a != b {
						t.Fatalf("section %v, block %d: got %s, want %s", pos, i, b, a)
					}
				}
			}
			if len(got.BlockEntities) != len(w.BlockEntities) || len(got.Entities) != len(w.Entities) {
				t.Fatalf("got %d block entities and %d entities, want %d and %d",
					len(got.BlockEntities), len(got.Entities), len(w.BlockEntities), len(w.Entities))
			}
			for pos, data := range w.BlockEntities {
				// Coordinates inside the data follow the region, everything else must be the same.
				if !bytes.Equal(withoutPosition(t, data), withoutPosition(t, got.BlockEntities[pos])) {
					t.Errorf("block entity at %v has changed", pos)
				}
			}
			for i, e := range w.Entities {
				g := got.Entities[i]
				if math.Abs(g.X-e.X)+math.Abs(g.Y-e.Y)+math.Abs(g.Z-e.Z) > 1e-6 {
					t.Errorf("entity %d moved from %v %v %v to %v %v %v", i, e.X, e.Y, e.Z, g.X, g.Y, g.Z)
				}
			}
		})
	}
}

func withoutPosition(t *testing.T, data []byte) []byte {
	t.Helper()
	c, err := nbt.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	out, err := nbt.Encode(c.With("x", int32(0)).With("y", int32(0)).With("z", int32(0)))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExportEmpty(t *testing.T) {
	w := &World{Palette: []string{litematic.Air}, Chunks: map[ChunkPos]*Chunk{{}: {}}}
	if _, err := Export(w, ExportInfo{Source: &litematic.File{}}); err == nil {
		t.Error("an empty project was exported")
	}
}
