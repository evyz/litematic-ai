package library_test

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/plan"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

var update = flag.Bool("update", false, "write the sample builds into builds/")

// samples are stand-ins drawn from plans, until real builds are added. Their doors face south.
var samples = map[string]string{
	"watchtower.litematic": `{"name":"Watchtower","parts":[
		{"type":"box","from":[1,0,1],"to":[5,2,5],"hollow":true,"block":"cobblestone"},
		{"type":"door","at":[3,1,5],"facing":"south","block":"spruce_door"},
		{"type":"line","from":[1,3,1],"to":[1,6,1],"radius":0,"block":"spruce_log"},
		{"type":"line","from":[5,3,1],"to":[5,6,1],"radius":0,"block":"spruce_log"},
		{"type":"line","from":[1,3,5],"to":[1,6,5],"radius":0,"block":"spruce_log"},
		{"type":"line","from":[5,3,5],"to":[5,6,5],"radius":0,"block":"spruce_log"},
		{"type":"box","from":[0,7,0],"to":[6,7,6],"hollow":false,"block":"spruce_planks"},
		{"type":"line","from":[0,8,0],"to":[0,9,0],"radius":0,"block":"spruce_log"},
		{"type":"line","from":[6,8,0],"to":[6,9,0],"radius":0,"block":"spruce_log"},
		{"type":"line","from":[0,8,6],"to":[0,9,6],"radius":0,"block":"spruce_log"},
		{"type":"line","from":[6,8,6],"to":[6,9,6],"radius":0,"block":"spruce_log"},
		{"type":"roof","from":[0,10,0],"to":[6,10,6],"stairs":"spruce_stairs","fill":"spruce_planks"}]}`,
	"castle-wall.litematic": `{"name":"Castle wall","parts":[
		{"type":"box","from":[0,0,0],"to":[15,6,2],"hollow":false,"block":"stone_bricks"},
		{"type":"box","from":[0,7,0],"to":[15,7,0],"hollow":false,"block":"stone_bricks"},
		{"type":"box","from":[0,7,2],"to":[15,7,2],"hollow":false,"block":"stone_bricks"},
		{"type":"box","from":[1,7,0],"to":[1,7,0],"hollow":false,"block":"air"},
		{"type":"box","from":[3,7,0],"to":[3,7,0],"hollow":false,"block":"air"},
		{"type":"box","from":[5,7,0],"to":[5,7,0],"hollow":false,"block":"air"},
		{"type":"box","from":[7,7,0],"to":[7,7,0],"hollow":false,"block":"air"},
		{"type":"box","from":[9,7,0],"to":[9,7,0],"hollow":false,"block":"air"},
		{"type":"box","from":[11,7,0],"to":[11,7,0],"hollow":false,"block":"air"},
		{"type":"box","from":[13,7,0],"to":[13,7,0],"hollow":false,"block":"air"},
		{"type":"box","from":[1,7,2],"to":[1,7,2],"hollow":false,"block":"air"},
		{"type":"box","from":[3,7,2],"to":[3,7,2],"hollow":false,"block":"air"},
		{"type":"box","from":[5,7,2],"to":[5,7,2],"hollow":false,"block":"air"},
		{"type":"box","from":[7,7,2],"to":[7,7,2],"hollow":false,"block":"air"},
		{"type":"box","from":[9,7,2],"to":[9,7,2],"hollow":false,"block":"air"},
		{"type":"box","from":[11,7,2],"to":[11,7,2],"hollow":false,"block":"air"},
		{"type":"box","from":[13,7,2],"to":[13,7,2],"hollow":false,"block":"air"},
		{"type":"box","from":[10,0,0],"to":[12,3,2],"hollow":false,"block":"air"},
		{"type":"box","from":[10,4,0],"to":[12,4,0],"hollow":false,"block":"mossy_stone_bricks"}]}`,
}

// TestSamples checks that the stand-ins in builds/ are drawn from these plans.
// go test ./internal/library -run TestSamples -update writes them again.
func TestSamples(t *testing.T) {
	for file, text := range samples {
		p, err := plan.Parse([]byte(text))
		if err != nil {
			t.Fatal(file, err)
		}
		bp, err := plan.Build(p)
		if err != nil {
			t.Fatal(file, err)
		}
		w := &world.World{Palette: []string{litematic.Air}, Chunks: map[world.ChunkPos]*world.Chunk{}, BlockEntities: map[world.Pos][]byte{}}
		index := map[string]uint16{litematic.Air: 0}
		for pos, block := range bp.Blocks {
			key := block.Key()
			id, ok := index[key]
			if !ok {
				id = uint16(len(w.Palette))
				index[key] = id
				w.Palette = append(w.Palette, key)
			}
			cp, i := world.Locate(pos)
			if w.Chunks[cp] == nil {
				w.Chunks[cp] = &world.Chunk{}
			}
			w.Chunks[cp][i] = id
		}
		// Minecraft 1.21.4, format 7: what Litematica writes now.
		source := &litematic.File{DataVersion: 4189, Version: 7, Author: "litematic-ai sample"}
		data, err := world.Export(w, world.ExportInfo{Name: p.Name, Source: source, Modified: time.Unix(1_800_000_000, 0)})
		if err != nil {
			t.Fatal(file, err)
		}
		name := filepath.Join("builds", file)
		if *update {
			if err := os.WriteFile(name, data, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		saved, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		a, errA := litematic.Decode(saved)
		b, errB := litematic.Decode(data)
		if errA != nil || errB != nil || a.TotalBlocks != b.TotalBlocks {
			t.Fatalf("%s differs from its plan, run with -update", file)
		}
	}
}
