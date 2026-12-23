package plan

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestProblems(t *testing.T) {
	stone := "stone"
	box := func(from, to [3]int) Part { return Part{Type: "box", From: from, To: to, Block: stone} }
	tests := []struct {
		name  string
		parts []Part
		want  []string
	}{
		{"one part in the air is the ground", []Part{box([3]int{2, 9, 2}, [3]int{4, 9, 4})}, nil},
		{"stacked", []Part{box([3]int{0, 0, 0}, [3]int{4, 0, 4}), box([3]int{2, 1, 2}, [3]int{2, 5, 2})}, nil},
		{"a corner holds", []Part{box([3]int{0, 0, 0}, [3]int{0, 3, 0}), box([3]int{1, 4, 1}, [3]int{3, 4, 3})}, nil},
		{
			"a crown above the trunk",
			[]Part{
				box([3]int{5, 0, 5}, [3]int{5, 6, 5}),
				{Type: "sphere", Center: [3]int{5, 13, 5}, Radius: 3, RadiusY: 2, Block: "oak_leaves"},
			},
			[]string{"Part 2: 137 blocks at x 2..8, y 11..15, z 2..8 hang in the air."},
		},
		{
			"two parts float together, an air part does not count",
			[]Part{
				box([3]int{0, 0, 0}, [3]int{9, 0, 9}),
				box([3]int{0, 5, 0}, [3]int{2, 5, 0}),
				box([3]int{3, 5, 0}, [3]int{3, 5, 0}),
				{Type: "box", From: [3]int{0, 1, 0}, To: [3]int{9, 4, 9}, Block: "air"},
				box([3]int{8, 5, 8}, [3]int{8, 5, 8}),
			},
			[]string{
				"Parts 2, 3: 4 blocks at x 0..3, y 5..5, z 0..0 hang in the air.",
				"Part 5: 1 block at x 8..8, y 5..5, z 8..8 hang in the air.",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := build(t, tt.parts...).Problems(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}

	// The examples for the model have no problems, and they have every ready object.
	data, err := os.ReadFile("../../../../contracts/plan.examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples []struct {
		Prompt string
		Plan   Plan
	}
	if err := json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}
	for _, e := range examples {
		bp, err := Build(e.Plan)
		if err != nil {
			t.Errorf("%s: %v", e.Prompt, err)
		} else if got := bp.Problems(); got != nil {
			t.Errorf("%s: %q", e.Prompt, got)
		}
	}

	// Mistakes that stop the build name the part.
	_, err = Build(Plan{Parts: []Part{box([3]int{0, 0, 0}, [3]int{1, 1, 1}), {Type: "box", To: [3]int{70, 0, 0}, Block: stone}}})
	if err == nil || !strings.HasPrefix(err.Error(), "part 2 (box): ") {
		t.Errorf("error: %v", err)
	}
}

func TestSettle(t *testing.T) {
	box := func(from, to [3]int) Part { return Part{Type: "box", From: from, To: to, Block: "stone"} }
	base := box([3]int{0, 0, 0}, [3]int{4, 0, 4})
	tests := []struct {
		name  string
		parts []Part
		want  []int // the lowest block of every part
	}{
		{"what stands does not move", []Part{base, box([3]int{2, 1, 2}, [3]int{2, 5, 2})}, []int{0, 1}},
		{"a small gap", []Part{base, box([3]int{1, 3, 1}, [3]int{3, 4, 3})}, []int{0, 1}},
		{"the largest gap", []Part{base, box([3]int{1, 4, 1}, [3]int{3, 4, 3})}, []int{0, 1}},
		{"too high", []Part{base, box([3]int{1, 5, 1}, [3]int{3, 5, 3})}, []int{0, 5}},
		{"next to the build it falls to the ground", []Part{base, box([3]int{9, 2, 9}, [3]int{9, 3, 9})}, []int{0, 0}},
		{"a corner is enough", []Part{base, box([3]int{5, 3, 5}, [3]int{5, 3, 5})}, []int{0, 1}},
		{"one after another", []Part{base, box([3]int{2, 3, 2}, [3]int{2, 3, 2}), box([3]int{2, 6, 2}, [3]int{2, 6, 2})}, []int{0, 1, 2}},
		{"it lands on a part that falls too", []Part{base, box([3]int{2, 7, 2}, [3]int{2, 7, 2}), box([3]int{2, 4, 2}, [3]int{2, 4, 2})}, []int{0, 2, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bp := build(t, tt.parts...)
			got := make([]int, len(tt.parts))
			for i := range got {
				got[i] = 1000
			}
			for p, part := range bp.owners {
				got[part-1] = min(got[part-1], p.Y)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
