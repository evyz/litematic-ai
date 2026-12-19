package world

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
)

const mocks = "../../../../mocks"

func load(t *testing.T, path string) (*litematic.File, *World) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := litematic.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	w, err := Build(file)
	if err != nil {
		t.Fatal(err)
	}
	return file, w
}

func TestLocate(t *testing.T) {
	tests := []struct {
		pos   Pos
		chunk ChunkPos
		index int
	}{
		{Pos{0, 0, 0}, ChunkPos{0, 0, 0}, 0},
		{Pos{15, 15, 15}, ChunkPos{0, 0, 0}, 4095},
		{Pos{16, 0, 0}, ChunkPos{1, 0, 0}, 0},
		{Pos{-1, -16, -17}, ChunkPos{-1, -1, -2}, 15*16 + 15},
	}
	for _, tt := range tests {
		if c, i := Locate(tt.pos); c != tt.chunk || i != tt.index {
			t.Errorf("Locate(%v) = %v, %d", tt.pos, c, i)
		}
	}
}

// Expected numbers come from docs/plan.md, section 8.
func TestChineseTree(t *testing.T) {
	file, w := load(t, filepath.Join(mocks, "chinese_tree.litematic"))
	r := file.Regions[0]
	if file.DataVersion != 3337 || len(file.Regions) != 1 || len(r.Palette) != 23 ||
		r.Min != (litematic.Vec3{}) || r.Size != (litematic.Vec3{X: 12, Y: 10, Z: 11}) {
		t.Fatalf("unexpected header: version %d, min %v, size %v, palette %d",
			file.DataVersion, r.Min, r.Size, len(r.Palette))
	}
	counts, total := map[string]int{}, 0
	for _, c := range w.Chunks {
		for _, id := range c {
			if id == 0 {
				continue
			}
			total++
			key := w.Palette[id]
			counts[key]++
			if name, _, ok := strings.Cut(key, "["); ok {
				counts[name]++
			}
		}
	}
	want := map[string]int{
		"minecraft:pink_wool": 64, "minecraft:grass_block[snowy=false]": 41,
		"minecraft:pink_carpet": 27, "minecraft:magenta_concrete": 23,
		"minecraft:spruce_wood[axis=y]": 25, "minecraft:spruce_wood[axis=x]": 7,
		"minecraft:spruce_wood[axis=z]": 4, "minecraft:dirt": 11, "minecraft:lily_pad": 4,
		"minecraft:mossy_cobblestone_slab": 5, "minecraft:cobblestone_slab": 3,
		"minecraft:big_dripleaf": 4, "minecraft:pink_stained_glass_pane": 7,
		"minecraft:soul_lantern": 2, "minecraft:soul_campfire": 1, "minecraft:grass": 1,
	}
	for key, n := range want {
		if counts[key] != n {
			t.Errorf("%s: got %d, want %d", key, counts[key], n)
		}
	}
	if total != 229 {
		t.Errorf("got %d blocks, want 229", total)
	}
}

// Every block of every sample must survive the split into chunks.
func TestSamples(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join(mocks, "*.litematic"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no samples found")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			file, w := load(t, path)
			inRegions := 0
			for i := range file.Regions {
				r := &file.Regions[i]
				mismatched := 0
				for y := range r.Size.Y {
					for z := range r.Size.Z {
						for x := range r.Size.X {
							want := r.Palette[r.State(r.Index(x, y, z))]
							if want == litematic.Air {
								continue
							}
							inRegions++
							got := w.Palette[w.At(Pos{r.Min.X + x, r.Min.Y + y, r.Min.Z + z})]
							if got != want {
								mismatched++
							}
						}
					}
				}
				// Only overlapping regions may legitimately differ.
				if mismatched > 0 && len(file.Regions) == 1 {
					t.Errorf("region %s: %d blocks differ", r.Name, mismatched)
				}
				t.Logf("region %q pos %v min %v size %v palette %d, overwritten %d",
					r.Name, r.Pos, r.Min, r.Size, len(r.Palette), mismatched)
			}
			if inRegions != file.TotalBlocks {
				t.Errorf("got %d blocks, metadata says %d", inRegions, file.TotalBlocks)
			}
			t.Logf("blocks %d, chunks %d, palette %d, block entities %d, entities %d",
				inRegions, len(w.Chunks), len(w.Palette), len(w.BlockEntities), len(w.Entities))
		})
	}
}
