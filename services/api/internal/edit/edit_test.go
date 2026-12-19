package edit

import (
	"testing"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

func compile(t *testing.T, r Request) *Operation {
	t.Helper()
	op, err := r.Compile()
	if err != nil {
		t.Fatal(err)
	}
	return op
}

func TestRules(t *testing.T) {
	tests := []struct{ name, from, to, block, want string }{
		{"any state", "grass_block", "air", "minecraft:grass_block[snowy=false]", "minecraft:air"},
		{"another block", "grass_block", "air", "minecraft:dirt", "minecraft:dirt"},
		{"one state", "oak_log[axis=x]", "stone", "minecraft:oak_log[axis=x]", "minecraft:stone"},
		{"another state", "oak_log[axis=x]", "stone", "minecraft:oak_log[axis=y]", "minecraft:oak_log[axis=y]"},
		{"any block", "*", "stone", "minecraft:dirt", "minecraft:stone"},
		{"any block is not air", "*", "stone", "minecraft:air", "minecraft:air"},
		{"air", "air", "glass", "minecraft:air", "minecraft:glass"},
		{"keeps the direction", "oak_stairs", "spruce_stairs",
			"minecraft:oak_stairs[facing=east,half=top]", "minecraft:spruce_stairs[facing=east,half=top]"},
		{"own state wins", "oak_stairs", "spruce_stairs[facing=west]",
			"minecraft:oak_stairs[facing=east,half=top]", "minecraft:spruce_stairs[facing=west]"},
		{"log to wood keeps the axis", "oak_log", "birch_wood", "minecraft:oak_log[axis=z]", "minecraft:birch_wood[axis=z]"},
		{"different shapes", "oak_stairs", "oak_slab", "minecraft:oak_stairs[facing=east]", "minecraft:oak_slab"},
		{"fence is not a gate", "oak_fence", "oak_fence_gate", "minecraft:oak_fence[east=true]", "minecraft:oak_fence_gate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			op := compile(t, Request{Type: "replace", Rules: []Rule{{tt.from, tt.to}}})
			b, _ := litematic.ParseBlock(tt.block)
			if got := op.result(b).Key(); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestRulesDoNotChain(t *testing.T) {
	op := compile(t, Request{Type: "replace", Rules: []Rule{{"stone", "dirt"}, {"dirt", "stone"}}})
	if got := op.result(litematic.Block{Name: "minecraft:stone"}).Name; got != "minecraft:dirt" {
		t.Errorf("stone became %s", got)
	}
	if got := op.result(litematic.Block{Name: "minecraft:dirt"}).Name; got != "minecraft:stone" {
		t.Errorf("dirt became %s", got)
	}
}

// Corners in any order, negative coordinates, a selection across section borders.
func TestFillAcrossSections(t *testing.T) {
	op := compile(t, Request{Type: "fill", From: [3]int{2, 1, -17}, To: [3]int{-3, 0, -15}, Block: "stone"})
	palette := NewPalette([]string{litematic.Air})
	applier := NewApplier(op, palette)
	lo, hi := op.Chunks()
	if lo != (world.ChunkPos{CX: -1, CY: 0, CZ: -2}) || hi != (world.ChunkPos{CX: 0, CY: 0, CZ: -1}) {
		t.Fatalf("sections from %v to %v", lo, hi)
	}
	w := world.World{Chunks: map[world.ChunkPos]*world.Chunk{}}
	total := 0
	for cx := lo.CX; cx <= hi.CX; cx++ {
		for cz := lo.CZ; cz <= hi.CZ; cz++ {
			pos, c := world.ChunkPos{CX: cx, CZ: cz}, new(world.Chunk)
			n, err := applier.Apply(pos, c)
			if err != nil {
				t.Fatal(err)
			}
			total += n
			w.Chunks[pos] = c
		}
	}
	if total != 6*2*3 {
		t.Errorf("changed %d blocks, want 36", total)
	}
	for x := -5; x <= 5; x++ {
		for z := -20; z <= -10; z++ {
			inside := x >= -3 && x <= 2 && z >= -17 && z <= -15
			if got := w.At(world.Pos{X: x, Y: 1, Z: z}) != 0; got != inside {
				t.Fatalf("block at %d 1 %d: %v", x, z, got)
			}
		}
	}
}

func TestCompileRejects(t *testing.T) {
	tests := map[string]Request{
		"unknown type": {Type: "explode"},
		"bad block":    {Type: "fill", Block: "Stone!"},
		"no bracket":   {Type: "fill", Block: "oak_log[axis=x"},
		"no rules":     {Type: "replace"},
		"too large":    {Type: "fill", Block: "stone", To: [3]int{1000, 1000, 1000}},
		"too far":      {Type: "fill", Block: "stone", From: [3]int{1 << 40}, To: [3]int{1 << 40}},
	}
	for name, r := range tests {
		if _, err := r.Compile(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestPlaceKeepsOtherBlocks(t *testing.T) {
	blocks := map[world.Pos]litematic.Block{{X: 0}: {Name: "minecraft:stone"}, {X: 2}: {Name: "minecraft:dirt"}}
	request, op, err := Place("Test", world.Pos{X: 15, Y: -1}, world.Pos{X: 3, Y: 1, Z: 1}, blocks)
	if err != nil {
		t.Fatal(err)
	}
	if request.To != [3]int{17, -1, 0} {
		t.Errorf("to %v", request.To)
	}
	palette := NewPalette([]string{litematic.Air, "minecraft:glass"})
	applier := NewApplier(op, palette)
	left, right := new(world.Chunk), new(world.Chunk)
	_, gap := world.Locate(world.Pos{X: 16, Y: -1})
	right[gap] = 1
	a, _ := applier.Apply(world.ChunkPos{CX: 0, CY: -1}, left)
	b, _ := applier.Apply(world.ChunkPos{CX: 1, CY: -1}, right)
	_, i := world.Locate(world.Pos{X: 15, Y: -1})
	_, j := world.Locate(world.Pos{X: 17, Y: -1})
	if a != 1 || b != 1 || palette.Keys[left[i]] != "minecraft:stone" ||
		palette.Keys[right[j]] != "minecraft:dirt" || right[gap] != 1 {
		t.Errorf("changed %d and %d, palette %v", a, b, palette.Keys)
	}
}
