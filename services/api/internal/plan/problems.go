package plan

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

// Problems finds what the model should fix in a plan that builds: parts that hang in the air. Blocks are
// held by their neighbours, diagonal ones too, down to the lowest level of the build, which stands on the
// ground. The text uses the numbers and coordinates of the plan, so the model can find what to move.
func (bp *Blueprint) Problems() []string {
	var problems []string
	for _, group := range pieces(bp.Blocks) {
		lo, hi := group[0], group[0]
		parts := map[int]bool{}
		for _, p := range group {
			lo = world.Pos{X: min(lo.X, p.X), Y: min(lo.Y, p.Y), Z: min(lo.Z, p.Z)}
			hi = world.Pos{X: max(hi.X, p.X), Y: max(hi.Y, p.Y), Z: max(hi.Z, p.Z)}
			parts[bp.owners[p]] = true
		}
		if lo.Y == 0 {
			continue
		}
		numbers := slices.Sorted(func(yield func(int) bool) {
			for n := range parts {
				if n > 0 && !yield(n) {
					return
				}
			}
		})
		names := make([]string, len(numbers))
		for i, n := range numbers {
			names[i] = fmt.Sprint(n)
		}
		c := bp.corner
		which := "Part " + strings.Join(names, ", ")
		if len(names) > 1 {
			which = "Parts " + strings.Join(names, ", ")
		}
		blocks := fmt.Sprint(len(group), " blocks")
		if len(group) == 1 {
			blocks = "1 block"
		}
		problems = append(problems, fmt.Sprintf("%s: %s at x %d..%d, y %d..%d, z %d..%d hang in the air.",
			which, blocks, lo.X+c.X, hi.X+c.X, lo.Y+c.Y, hi.Y+c.Y, lo.Z+c.Z, hi.Z+c.Z))
	}
	return problems
}

// pieces splits blocks into groups that touch each other, sides, edges or corners, the largest first.
func pieces(blocks map[world.Pos]litematic.Block) [][]world.Pos {
	seen := make(map[world.Pos]bool, len(blocks))
	var out [][]world.Pos
	for start := range blocks {
		if seen[start] {
			continue
		}
		seen[start] = true
		group := []world.Pos{start}
		for i := 0; i < len(group); i++ {
			p := group[i]
			for dx := -1; dx <= 1; dx++ {
				for dy := -1; dy <= 1; dy++ {
					for dz := -1; dz <= 1; dz++ {
						next := world.Pos{X: p.X + dx, Y: p.Y + dy, Z: p.Z + dz}
						if _, ok := blocks[next]; ok && !seen[next] {
							seen[next] = true
							group = append(group, next)
						}
					}
				}
			}
		}
		out = append(out, group)
	}
	slices.SortStableFunc(out, func(a, b []world.Pos) int { return cmp.Compare(len(b), len(a)) })
	return out
}
