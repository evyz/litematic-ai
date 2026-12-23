package plan

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

// Problems finds what the model should fix in a plan that builds: parts that hang in the air, too high for settle. Blocks are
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

// maxDrop is how far a hanging part is lowered. A larger gap is not a slip, so the model has to fix it.
const maxDrop = 3

// settle lowers parts that hang a little above the rest of the build. The model often misses by a block or two,
// and when it is asked to fix that, it draws another build.
func (b *builder) settle() {
	ground := math.MaxInt
	for p := range b.blocks {
		ground = min(ground, p.Y)
	}
	for range maxParts {
		if !b.settleOne(ground) {
			return
		}
	}
}

// settleOne lowers the highest part that can be lowered. It may land on a part that hangs too, then they are one
// part and go down together, so the gap between them does not grow.
func (b *builder) settleOne(ground int) bool {
	lowest := map[world.Pos][]world.Pos{}
	for _, group := range pieces(b.blocks) {
		if low := slices.MinFunc(group, fromBelow); low.Y > ground {
			lowest[low] = group
		}
	}
	order := slices.SortedFunc(maps.Keys(lowest), fromBelow)
	for _, low := range slices.Backward(order) {
		if drop := b.gap(lowest[low], low.Y-ground); drop > 0 {
			b.lower(lowest[low], drop)
			return true
		}
	}
	return false
}

func fromBelow(p, q world.Pos) int {
	return cmp.Or(cmp.Compare(p.Y, q.Y), cmp.Compare(p.X, q.X), cmp.Compare(p.Z, q.Z))
}

// gap is how far to lower a group until it touches other blocks or the ground, 0 if that is too far.
func (b *builder) gap(group []world.Pos, toGround int) int {
	own := make(map[world.Pos]bool, len(group))
	for _, p := range group {
		own[p] = true
	}
	for drop := 1; drop <= maxDrop; drop++ {
		if drop == toGround {
			return drop
		}
		for _, p := range group {
			for dx := -1; dx <= 1; dx++ {
				for dz := -1; dz <= 1; dz++ {
					// Higher blocks around were checked with a smaller drop.
					next := world.Pos{X: p.X + dx, Y: p.Y - drop - 1, Z: p.Z + dz}
					if _, ok := b.blocks[next]; ok && !own[next] {
						return drop
					}
				}
			}
		}
	}
	return 0
}

func (b *builder) lower(group []world.Pos, drop int) {
	// From below, so that a block never replaces one that has not moved yet.
	slices.SortFunc(group, fromBelow)
	for _, p := range group {
		to := world.Pos{X: p.X, Y: p.Y - drop, Z: p.Z}
		b.blocks[to], b.owners[to] = b.blocks[p], b.owners[p]
		delete(b.blocks, p)
		delete(b.owners, p)
	}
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
