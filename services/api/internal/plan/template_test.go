package plan

import (
	"strings"
	"testing"

	"github.com/evyz/litematic-ai/services/api/internal/library"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

func TestLibrary(t *testing.T) {
	entries, err := library.All()
	if err != nil || len(entries) == 0 {
		t.Fatal(len(entries), err)
	}
	for _, e := range entries {
		bp, err := Build(Plan{Parts: []Part{{Type: "template", Name: e.Name}}})
		if err != nil {
			t.Fatalf("%s: %v", e.Name, err)
		}
		if bp.Size != (world.Pos{X: e.Size[0], Y: e.Size[1], Z: e.Size[2]}) {
			t.Errorf("%s: size %v, want %v", e.Name, bp.Size, e.Size)
		}
		if problems := bp.Problems(); len(problems) > 0 {
			t.Errorf("%s: %v", e.Name, problems)
		}
	}
}

func TestTemplate(t *testing.T) {
	tower, err := library.Get("watchtower")
	if err != nil {
		t.Fatal(err)
	}
	place := func(p Part) (*Blueprint, error) {
		p.Type, p.Name = "template", "watchtower"
		return Build(Plan{Parts: []Part{p}})
	}

	// Two more copies of the four layers of posts.
	high, err := place(Part{Repeat: 2})
	if err != nil {
		t.Fatal(err)
	}
	if want := tower.Size[1] + 2*4; high.Size.Y != want {
		t.Fatalf("height %d, want %d", high.Size.Y, want)
	}
	if problems := high.Problems(); len(problems) > 0 {
		t.Fatal(problems)
	}

	// Turned to the east: the door is on the side with the largest x, the build is still 7 x 7.
	east, err := place(Part{Facing: "east", Materials: []Swap{{From: "cobblestone", To: "sandstone"}}})
	if err != nil {
		t.Fatal(err)
	}
	doors, sand := 0, 0
	for p, b := range east.Blocks {
		switch {
		case strings.HasSuffix(b.Name, "_door"):
			doors++
			if p.X != east.Size.X-2 || b.Props["facing"] != "east" {
				t.Errorf("door at %v facing %s", p, b.Props["facing"])
			}
		case b.Name == "minecraft:cobblestone":
			t.Fatal("cobblestone is left")
		case b.Name == "minecraft:sandstone":
			sand++
		}
	}
	if doors != 2 || sand == 0 {
		t.Fatalf("%d door halves, %d sandstone", doors, sand)
	}

	for _, c := range []struct {
		part Part
		want string
	}{
		{Part{Repeat: 6}, "repeat"},
		{Part{Materials: []Swap{{From: "dirt", To: "stone"}}}, "cannot be replaced"},
		{Part{Materials: []Swap{{From: "spruce_stairs", To: "stone"}}}, "stairs"},
		{Part{Facing: "up"}, "facing"},
	} {
		if _, err := place(c.part); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.part, err)
		}
	}
	if _, err := Build(Plan{Parts: []Part{{Type: "template", Name: "palace"}}}); err == nil ||
		!strings.Contains(err.Error(), "castle-wall, watchtower") {
		t.Errorf("unknown name: %v", err)
	}
}
