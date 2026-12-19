package plan

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/evyz/litematic-ai/services/api/internal/world"
)

// The same file is checked against the JSON Schema by the Python tests, and the model sees it.
func TestExamples(t *testing.T) {
	data, err := os.ReadFile("../../../../contracts/plan.examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples []struct {
		Prompt string
		Plan   Plan
	}
	if err := json.Unmarshal(data, &examples); err != nil || len(examples) == 0 {
		t.Fatal(len(examples), err)
	}
	for _, e := range examples {
		if _, err := Build(e.Plan); err != nil {
			t.Errorf("%s: %v", e.Prompt, err)
		}
	}
}

func testHouse(width, depth, floors int, facing string) Part {
	return Part{
		Type: "house", At: [3]int{1, 0, 1}, Width: width, Depth: depth, Floors: floors, Facing: facing,
		Walls: "spruce_planks", Corners: "spruce_log", Floor: "oak_planks", Roof: "dark_oak_stairs", Door: "spruce_door",
	}
}

func TestHouse(t *testing.T) {
	// The roof goes from 0 to 8, so the walls keep their coordinates.
	bp := build(t, testHouse(7, 5, 1, "south"))
	if bp.Size != (world.Pos{X: 9, Y: 9, Z: 7}) {
		t.Errorf("size %v", bp.Size)
	}
	for _, tt := range []struct {
		x, y, z int
		want    string
	}{
		{1, 2, 1, "minecraft:spruce_log[axis=y]"},
		{4, 0, 3, "minecraft:oak_planks"},
		{4, 4, 3, "minecraft:oak_planks"},
		{4, 1, 3, ""},
		{4, 3, 3, "minecraft:lantern[hanging=true,waterlogged=false]"},
		{4, 1, 5, "minecraft:spruce_door[facing=north,half=lower,hinge=left,open=false,powered=false]"},
		{4, 2, 5, "minecraft:spruce_door[facing=north,half=upper,hinge=left,open=false,powered=false]"},
		{4, 1, 4, ""}, // behind the door
		{4, 1, 6, ""}, // in front of the door
		{6, 2, 5, "minecraft:glass_pane[east=true,north=false,south=false,waterlogged=false,west=true]"},
		{4, 5, 0, "minecraft:dark_oak_stairs[facing=south,half=bottom,shape=straight,waterlogged=false]"},
		{4, 5, 6, "minecraft:dark_oak_stairs[facing=north,half=bottom,shape=straight,waterlogged=false]"},
		{4, 8, 3, "minecraft:spruce_planks"}, // ridge
		{0, 5, 3, "minecraft:spruce_planks"}, // gable
	} {
		if got := at(bp, tt.x, tt.y, tt.z); got != tt.want {
			t.Errorf("%d %d %d: got %q, want %q", tt.x, tt.y, tt.z, got, tt.want)
		}
	}
}

// Every size must have a free door, windows only in walls, and a way up.
func TestHouseSizes(t *testing.T) {
	t.Parallel()
	for width := 5; width <= 30; width++ {
		for depth := 5; depth <= 30; depth += 3 {
			for side, facing := range directions {
				house := testHouse(width, depth, 2, facing)
				house.Wing = []string{"none", "left", "right"}[(width+depth/3+side)%3]
				bp := build(t, house)
				doors, panes, ladders := 0, 0, 0
				for p, block := range bp.Blocks {
					switch block.Name {
					case "minecraft:spruce_door":
						doors++
						for _, step := range []string{directions[side], directions[(side+2)%4]} {
							if got := at(bp, p.X+offsets[step].X, p.Y, p.Z+offsets[step].Z); got != "" {
								t.Fatalf("%dx%d %s: %s blocks the door", width, depth, facing, got)
							}
						}
					case "minecraft:glass_pane":
						panes++
						if !outside(bp, p) {
							t.Fatalf("%dx%d %s: glass inside at %v", width, depth, facing, p)
						}
					case "minecraft:ladder":
						ladders++
						back := offsets[directions[(side+2)%4]]
						if got := at(bp, p.X+back.X, p.Y, p.Z+back.Z); got != "minecraft:spruce_planks" {
							t.Fatalf("%dx%d %s: the ladder hangs on %q", width, depth, facing, got)
						}
					}
				}
				if n := connected(bp); n != len(bp.Blocks) {
					t.Fatalf("%dx%d %s: something floats", width, depth, facing)
				}
				if doors != 2 || panes < 12 || ladders != 4 {
					t.Fatalf("%dx%d %s: %d doors, %d panes, %d ladders", width, depth, facing, doors, panes, ladders)
				}
			}
		}
	}
}

// outside tells whether a block can be seen from far away on its own level.
func outside(bp *Blueprint, p world.Pos) bool {
	for _, step := range offsets {
		free := true
		for q := (world.Pos{X: p.X + step.X, Y: p.Y, Z: p.Z + step.Z}); free && q.X >= 0 && q.Z >= 0 && q.X < bp.Size.X && q.Z < bp.Size.Z; q.X, q.Z = q.X+step.X, q.Z+step.Z {
			_, taken := bp.Blocks[q]
			free = !taken
		}
		if free {
			return true
		}
	}
	return false
}

func TestWing(t *testing.T) {
	house := testHouse(15, 13, 1, "south")
	house.Wing = "left"
	bp := build(t, house)
	// The wing is in front on the left, the yard on the right is empty.
	if at(bp, 1, 2, 13) == "" || at(bp, 15, 2, 13) != "" || at(bp, 15, 2, 1) == "" {
		t.Error("wrong shape")
	}
	for p := range bp.Blocks {
		if p.Y == 0 && at(bp, p.X, 4, p.Z) == "" {
			t.Fatalf("no ceiling over %v", p)
		}
	}
}

func TestTowers(t *testing.T) {
	t.Parallel()
	for _, shape := range []string{"round", "square"} {
		for _, top := range []string{"pointed", "battlements"} {
			for radius := 3; radius <= 12; radius++ {
				for height := 12; height <= 60; height += 4 {
					bp := build(t, Part{
						Type: "tower", At: [3]int{20, 0, 20}, Shape: shape, Top: top, Radius: radius, Height: height, Facing: "east",
						Walls: "stone_bricks", Trim: "andesite", Roof: "deepslate_tiles", Door: "oak_door",
					})
					name := fmt.Sprint(shape, " ", top, " ", radius, "x", height)
					if bp.Size != (world.Pos{X: 2*radius + 3, Y: height, Z: 2*radius + 3}) || connected(bp) != len(bp.Blocks) {
						t.Fatalf("%s: size %v", name, bp.Size)
					}
					door := world.Pos{X: 2*radius + 1, Y: 1, Z: radius + 1}
					if got := bp.Blocks[door]; got.Name != "minecraft:oak_door" || got.Props["facing"] != "west" {
						t.Fatalf("%s: door %v", name, got)
					}
					if at(bp, door.X-1, 1, door.Z) != "" || at(bp, door.X+1, 1, door.Z) != "" {
						t.Fatalf("%s: the door is blocked", name)
					}
					for p, block := range bp.Blocks {
						if block.Name == "minecraft:ladder" && (bp.Blocks[world.Pos{X: p.X - 1, Y: p.Y, Z: p.Z}].Name == "" || block.Props["facing"] != "east") {
							t.Fatalf("%s: the ladder has no wall at %v", name, p)
						}
					}
				}
			}
		}
	}
}

func TestBridges(t *testing.T) {
	t.Parallel()
	for _, along := range []string{"x", "z"} {
		for length := 9; length <= 60; length += 3 {
			for height := 2; height <= 15; height++ {
				bp := build(t, Part{
					Type: "bridge", Along: along, Length: length, Width: 5, Height: height,
					Block: "stone_bricks", Deck: "spruce_planks", Rail: "spruce_fence",
				})
				deck := map[int]int{}
				open := 0
				for p, block := range bp.Blocks {
					if block.Name == "minecraft:spruce_planks" {
						i, side := p.X, p.Z
						if along == "z" {
							i, side = p.Z, p.X
						}
						deck[i] = p.Y
						if side == 2 && p.Y > 0 && at(bp, p.X, 0, p.Z) == "" {
							open++
						}
					}
				}
				for i := range length {
					if i > 0 && abs(deck[i]-deck[i-1]) > 1 {
						t.Fatalf("%s %d %d: too steep at %d", along, length, height, i)
					}
				}
				if len(deck) != length || open < 3 || deck[0] != 0 || connected(bp) != len(bp.Blocks) {
					t.Fatalf("%s %d %d: deck %d, open %d", along, length, height, len(deck), open)
				}
			}
		}
	}
}

func TestTrees(t *testing.T) {
	t.Parallel()
	for _, shape := range []string{"round", "wide", "cone"} {
		for height := 5; height <= 45; height += 4 {
			for crown := 2; crown <= 14; crown += 3 {
				for trunk := 0; trunk <= 4; trunk++ {
					bp := build(t, Part{
						Type: "tree", At: [3]int{30, 3, 30}, Shape: shape, Height: height, TrunkRadius: trunk, CrownRadius: crown,
						Trunk: "oak_log", Leaves: "oak_leaves",
					})
					if n := connected(bp); n != len(bp.Blocks) {
						t.Fatalf("%s %d %d %d: %d of %d blocks float", shape, height, crown, trunk, len(bp.Blocks)-n, len(bp.Blocks))
					}
					if diff := bp.Size.Y - height; diff < -2 || diff > 1 {
						t.Errorf("%s: height %d, want %d", shape, bp.Size.Y, height)
					}
				}
			}
		}
	}
}

// connected counts blocks that touch each other, diagonals too, starting from the ground.
func connected(bp *Blueprint) int {
	seen := map[world.Pos]bool{}
	var stack []world.Pos
	for p := range bp.Blocks {
		if p.Y == 0 {
			stack, seen[p] = append(stack, p), true
		}
	}
	for len(stack) > 0 {
		p := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for i := range 27 {
			next := world.Pos{X: p.X + i%3 - 1, Y: p.Y + i/3%3 - 1, Z: p.Z + i/9 - 1}
			if _, ok := bp.Blocks[next]; ok && !seen[next] {
				stack, seen[next] = append(stack, next), true
			}
		}
	}
	return len(seen)
}

func TestFountains(t *testing.T) {
	t.Parallel()
	for radius := 3; radius <= 15; radius++ {
		for tiers := 1; tiers <= 4; tiers++ {
			bp := build(t, Part{Type: "fountain", At: [3]int{20, 0, 20}, Radius: radius, Tiers: tiers, Block: "stone_bricks", Trim: "quartz_block"})
			for p, block := range bp.Blocks {
				if block.Name != "minecraft:water" || block.Props["level"] != "0" || p.Y == bp.Size.Y-1 {
					continue
				}
				for _, step := range []world.Pos{{X: 1}, {X: -1}, {Z: 1}, {Z: -1}, {Y: -1}} {
					if at(bp, p.X+step.X, p.Y+step.Y, p.Z+step.Z) == "" {
						t.Fatalf("radius %d, %d tiers: water leaks at %v", radius, tiers, p)
					}
				}
			}
			if bp.Size.X != 2*radius+1 || connected(bp) != len(bp.Blocks) {
				t.Errorf("radius %d, %d tiers: size %v", radius, tiers, bp.Size)
			}
		}
	}
}
