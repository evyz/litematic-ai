package plan

import (
	"reflect"
	"testing"

	"github.com/evyz/litematic-ai/services/api/internal/world"
)

func build(t *testing.T, parts ...Part) *Blueprint {
	t.Helper()
	bp, err := Build(Plan{Name: "test", Parts: parts})
	if err != nil {
		t.Fatal(err)
	}
	return bp
}

func at(bp *Blueprint, x, y, z int) string {
	block, ok := bp.Blocks[world.Pos{X: x, Y: y, Z: z}]
	if !ok {
		return ""
	}
	return block.Key()
}

func TestShapes(t *testing.T) {
	stone := "stone"
	tests := []struct {
		name string
		part Part
		size world.Pos
		n    int
	}{
		{"box", Part{Type: "box", From: [3]int{5, 5, 5}, To: [3]int{3, 4, 2}, Block: stone}, world.Pos{X: 3, Y: 2, Z: 4}, 24},
		{"hollow box", Part{Type: "box", To: [3]int{3, 3, 3}, Hollow: true, Block: stone}, world.Pos{X: 4, Y: 4, Z: 4}, 56},
		{"line", Part{Type: "line", To: [3]int{4, 2, 0}, Block: stone}, world.Pos{X: 5, Y: 3, Z: 1}, 5},
		{"dot", Part{Type: "line", Block: stone}, world.Pos{X: 1, Y: 1, Z: 1}, 1},
		{"thick line", Part{Type: "line", From: [3]int{5, 5, 5}, To: [3]int{5, 5, 5}, Radius: 1, Block: stone}, world.Pos{X: 3, Y: 3, Z: 3}, 7},
		{"column", Part{Type: "cylinder", Height: 5, Block: stone}, world.Pos{X: 1, Y: 5, Z: 1}, 5},
		{"pipe", Part{Type: "cylinder", Radius: 1, TopRadius: 1, Height: 2, Hollow: true, Block: stone}, world.Pos{X: 3, Y: 2, Z: 3}, 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bp := build(t, tt.part)
			if bp.Size != tt.size || len(bp.Blocks) != tt.n {
				t.Errorf("size %v, %d blocks, want %v and %d", bp.Size, len(bp.Blocks), tt.size, tt.n)
			}
		})
	}

	sphere := build(t, Part{Type: "sphere", Center: [3]int{8, 8, 8}, Radius: 5, RadiusY: 3, Block: stone})
	shell := build(t, Part{Type: "sphere", Center: [3]int{8, 8, 8}, Radius: 5, RadiusY: 3, Hollow: true, Block: stone})
	if sphere.Size != (world.Pos{X: 11, Y: 7, Z: 11}) || shell.Size != sphere.Size {
		t.Errorf("sphere %v, shell %v", sphere.Size, shell.Size)
	}
	if at(sphere, 5, 3, 5) == "" || at(shell, 5, 3, 5) != "" {
		t.Error("wrong center of a sphere")
	}
	cone := build(t, Part{Type: "cylinder", Center: [3]int{5, 0, 5}, Radius: 4, Height: 5, Block: stone})
	if cone.Size != (world.Pos{X: 9, Y: 5, Z: 9}) || at(cone, 4, 4, 4) == "" || at(cone, 3, 4, 4) != "" {
		t.Errorf("cone %v", cone.Size)
	}
}

func TestShapesDoNotDamageObjects(t *testing.T) {
	house := testHouse(9, 7, 1, "south")
	alone := build(t, house)
	damaged := build(t, house,
		Part{Type: "box", From: [3]int{1, 1, 1}, To: [3]int{9, 3, 7}, Block: "air"},
		Part{Type: "box", From: [3]int{3, 2, 2}, To: [3]int{6, 3, 5}, Block: "glass_pane"},
		Part{Type: "ground", Width: 11, Depth: 9, Block: "grass_block"})
	for p, block := range alone.Blocks {
		if got := at(damaged, p.X, p.Y, p.Z); got != block.Key() {
			t.Fatalf("%v: got %q, want %q", p, got, block.Key())
		}
	}
	if at(damaged, 4, 2, 4) != "" || at(damaged, 0, 0, 0) != "minecraft:grass_block[snowy=false]" {
		t.Error("glass in the room or no ground")
	}
}

func TestAirCutsHoles(t *testing.T) {
	bp := build(t,
		Part{Type: "box", To: [3]int{4, 4, 4}, Block: "stone"},
		Part{Type: "box", From: [3]int{1, 1, 0}, To: [3]int{3, 3, 4}, Block: "air"})
	if len(bp.Blocks) != 125-45 || at(bp, 2, 2, 2) != "" {
		t.Errorf("%d blocks", len(bp.Blocks))
	}
}

func TestRotate(t *testing.T) {
	bp := build(t,
		Part{Type: "box", To: [3]int{4, 0, 2}, Block: "stone"},
		Part{Type: "line", To: [3]int{4, 0, 0}, Block: "oak_log"},
		Part{Type: "door", At: [3]int{0, 1, 2}, Facing: "west", Block: "oak_door"})
	turned := bp.Rotate(1)
	if turned.Size != (world.Pos{X: 3, Y: 3, Z: 5}) {
		t.Errorf("size %v", turned.Size)
	}
	// North-west goes to north-east.
	if got := at(turned, 2, 0, 0); got != "minecraft:oak_log[axis=z]" {
		t.Errorf("log: %q", got)
	}
	if got := at(turned, 0, 1, 0); got != "minecraft:oak_door[facing=north,half=lower,hinge=left,open=false,powered=false]" {
		t.Errorf("door: %q", got)
	}
	same := func(a, b *Blueprint) bool { return a.Size == b.Size && reflect.DeepEqual(a.Blocks, b.Blocks) }
	if !same(bp, bp.Rotate(4)) || !same(bp.Rotate(1).Rotate(3), bp) {
		t.Error("a full turn changes the build")
	}
}

func TestBuildRejects(t *testing.T) {
	big := Part{Type: "box", To: [3]int{63, 63, 63}, Block: "stone"}
	tests := map[string][]Part{
		"empty":      nil,
		"only air":   {{Type: "box", Block: "air"}},
		"unknown":    {{Type: "pyramid", Block: "stone"}},
		"bad block":  {{Type: "box", Block: "Stone!"}},
		"outside":    {{Type: "box", To: [3]int{64, 0, 0}, Block: "stone"}},
		"negative":   {{Type: "sphere", Radius: -1, Block: "stone"}},
		"bad facing": {{Type: "door", Facing: "up", Block: "oak_door"}},
		"no size":    {{Type: "house", Facing: "south", Walls: "stone", Corners: "stone", Floor: "stone", Roof: "oak_stairs", Door: "oak_door"}},
		"air tree":   {{Type: "tree", Shape: "round", Height: 9, CrownRadius: 3, Trunk: "oak_log", Leaves: "air"}},
		"bad tower":  {{Type: "tower", Shape: "round", Top: "flat", Radius: 4, Height: 20, Facing: "south", Walls: "stone", Trim: "stone", Roof: "stone", Door: "oak_door"}},
		"bad bridge": {{Type: "bridge", Along: "y", Length: 20, Width: 5, Height: 4, Block: "stone", Deck: "stone", Rail: "oak_fence"}},
		"bad shape":  {{Type: "tree", Shape: "cube", Height: 9, CrownRadius: 3, Trunk: "oak_log", Leaves: "oak_leaves"}},
		"too large":  {big, big, big, big, big, big, big, big},
	}
	for name, parts := range tests {
		if _, err := Build(Plan{Parts: parts}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
