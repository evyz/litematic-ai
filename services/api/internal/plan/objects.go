package plan

import (
	"errors"
	"fmt"
	"math"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
)

// Ready objects: the model only chooses sizes and materials.
// It is bad at coordinates, so all details are placed here and in buildings.go.

func between(name string, v, low, high int) error {
	if v < low || v > high {
		return fmt.Errorf("%s is %d, expected from %d to %d", name, v, low, high)
	}
	return nil
}

func parseBlocks(names ...string) ([]litematic.Block, error) {
	out := make([]litematic.Block, len(names))
	for i, name := range names {
		block, err := litematic.ParseBlock(name)
		if err != nil {
			return nil, err
		}
		if block.Name == litematic.Air {
			return nil, errors.New("air cannot be a material")
		}
		out[i] = withDefaults(block, "y")
	}
	return out, nil
}

// tree stands on At, the middle of the trunk. Its top is Height blocks above.
func (b *builder) tree(p Part) error {
	if err := errors.Join(
		between("height", p.Height, 5, 45), between("trunkRadius", p.TrunkRadius, 0, 4), between("crownRadius", p.CrownRadius, 2, 14),
	); err != nil {
		return err
	}
	materials, err := parseBlocks(p.Trunk, p.Leaves)
	if err != nil {
		return err
	}
	trunk, leaves := materials[0], materials[1]
	x, y, z, top := p.At[0], p.At[1], p.At[2], p.At[1]+p.Height-1
	r, h := float64(p.CrownRadius), float64(p.Height)

	trunkTop := top - 2
	var branches []Part
	switch p.Shape {
	case "cone":
		// Rows of branches: every second layer is narrower.
		base := y + max(2, p.Height/6)
		for level := base; level <= top; level++ {
			radius := r * float64(top-level) / float64(top-base)
			if (top-level)%2 == 0 {
				radius *= 0.7
			}
			b.blob(x, level, z, radius+0.3, 0.6, leaves)
		}
	case "round", "wide":
		count, ry, spread := 5, min(r*0.8, h*0.33), 0.5
		if p.Shape == "wide" {
			count, ry, spread = 6, min(r*0.4, h*0.25), 0.62
		}
		ry = max(ry, 1.5)
		middle := top - int(ry)
		trunkTop = middle
		b.blob(x, middle, z, r*0.72, ry, leaves)
		// Smaller crowns around the main one, each has its own branch.
		for i := range count {
			turn := 2 * math.Pi * (float64(i) + 0.6*noise(x, i, z)) / float64(count)
			cx := x + int(math.Round(math.Cos(turn)*r*spread))
			cz := z + int(math.Round(math.Sin(turn)*r*spread))
			cy := middle - int(math.Round(ry*(0.1+0.5*noise(i, y, z))))
			b.blob(cx, cy, cz, r*(1-spread), max(ry*0.65, 1.2), leaves)
			branches = append(branches, Part{
				From: [3]int{x, max(y+2, cy-max(1, p.CrownRadius/3)), z}, To: [3]int{cx, cy, cz},
			})
		}
	default:
		return errors.New("unknown shape")
	}

	for _, branch := range branches {
		b.line(branch, trunk)
	}
	for level := y; level <= trunkTop; level++ {
		// Slightly wider at the ground and thinner at the top.
		radius := float64(p.TrunkRadius) * (1 - 0.6*float64(level-y)/float64(trunkTop-y))
		b.disc(x, level, z, radius, trunk)
	}
	return nil
}

// blob is an ellipsoid of leaves with an uneven surface.
func (b *builder) blob(x, y, z int, r, ry float64, block litematic.Block) {
	n, ny := int(r+1), int(ry+1)
	uneven := min(0.3, 2/(r+0.4)) // at most one block, or single leaves would float
	for dx := -n; dx <= n; dx++ {
		for dy := -ny; dy <= ny; dy++ {
			for dz := -n; dz <= n; dz++ {
				distance := float64(dx*dx+dz*dz)/((r+0.4)*(r+0.4)) + float64(dy*dy)/((ry+0.4)*(ry+0.4))
				if distance <= 1-uneven*noise(x+dx, y+dy, z+dz) {
					b.set(x+dx, y+dy, z+dz, block)
				}
			}
		}
	}
}

// noise is from 0 to 1 and always the same for one place, so a plan always gives the same build.
func noise(x, y, z int) float64 {
	n := uint32(x)*374761393 + uint32(y)*668265263 + uint32(z)*2147483647
	n = (n ^ n>>13) * 1274126177
	return float64((n^n>>16)&0xffff) / 0xffff
}

func (b *builder) disc(x, y, z int, r float64, block litematic.Block) {
	n := int(r + 1)
	for dx := -n; dx <= n; dx++ {
		for dz := -n; dz <= n; dz++ {
			if float64(dx*dx+dz*dz) <= (r+0.5)*(r+0.5) {
				b.set(x+dx, y, z+dz, block)
			}
		}
	}
}

// fountain stands on At, the middle of its floor. Bowls get smaller to the top.
func (b *builder) fountain(p Part) error {
	if err := errors.Join(between("radius", p.Radius, 3, 15), between("tiers", p.Tiers, 1, 4)); err != nil {
		return err
	}
	materials, err := parseBlocks(p.Block, p.Trim)
	if err != nil {
		return err
	}
	block, trim := materials[0], materials[1]
	water := func(level string) litematic.Block {
		return litematic.Block{Name: "minecraft:water", Props: map[string]string{"level": level}}
	}

	x, y, z := p.At[0], p.At[1], p.At[2]
	base, radius := y, p.Radius
	for tier := 0; ; tier++ {
		r := float64(radius)
		b.disc(x, base, z, r, block)
		b.disc(x, base+1, z, r, trim)
		b.disc(x, base+1, z, r-1, water("0"))
		next := max(2, int(math.Round(r*0.55)))
		if tier == p.Tiers-1 || next >= radius {
			break
		}
		base, radius = base+3, next
	}
	for level := y + 1; level <= base+3; level++ {
		b.set(x, level, z, trim)
	}
	// The stream: a source on the pillar flows to four sides and falls into the upper bowl.
	b.set(x, base+4, z, water("0"))
	for _, dir := range directions {
		sx, sz := x+offsets[dir].X, z+offsets[dir].Z
		b.set(sx, base+4, sz, water("1"))
		for level := base + 2; level <= base+3; level++ {
			b.set(sx, level, sz, water("8"))
		}
	}
	return nil
}
