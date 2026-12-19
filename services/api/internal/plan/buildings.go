package plan

import (
	"errors"
	"math"
	"slices"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

// Buildings are drawn facing south around their own zero and then turned to the right side.

const (
	// storey is the height of one floor of a house: three free blocks and the ceiling.
	storey = 4
	// minWingWidth is the width of a house that has space for a wing and a door next to it.
	minWingWidth = 11
)

type cell struct{ x, z int }

// local is a separate drawing. Unlike in the main one, air stays in it and later clears the place.
func local() *builder { return &builder{blocks: map[world.Pos]litematic.Block{}} }

func (b *builder) clear(x, y, z int) {
	b.blocks[world.Pos{X: x, Y: y, Z: z}] = litematic.Block{Name: litematic.Air}
}

// paste turns a drawing that faces south and puts its smallest corner at the given place.
func (b *builder) paste(drawing *builder, facing string, x, y, z int) error {
	side := slices.Index(directions, facing)
	if side < 0 {
		return errors.New("unknown facing")
	}
	b.work += drawing.work
	for p, block := range drawing.finish().Rotate(side + 2).Blocks {
		b.set(x+p.X, y+p.Y, z+p.Z, block)
	}
	return nil
}

// house stands on At, the corner with the smallest x and z. The roof is one block wider than the walls.
func (b *builder) house(p Part) error {
	if err := errors.Join(
		between("width", p.Width, 5, 30), between("depth", p.Depth, 5, 30), between("floors", p.Floors, 1, 5),
	); err != nil {
		return err
	}
	materials, err := parseBlocks(p.Walls, p.Corners, p.Floor, p.Door, "glass_pane", "lantern", p.Roof)
	if err != nil {
		return err
	}
	walls, corners, floor, door, glass, lantern, stairs := materials[0], materials[1], materials[2], materials[3], materials[4], materials[5], materials[6]

	width, depth := p.Width, p.Depth
	if p.Facing == "east" || p.Facing == "west" {
		width, depth = depth, width
	}
	// The wing goes to the front from one end of the house.
	body, wing := depth, 0
	if (p.Wing == "left" || p.Wing == "right") && width >= minWingWidth && depth >= 9 {
		body = max(5, depth*3/5)
		wing = min(max(5, width*2/5), body)
	}
	inside := func(x, z int) bool {
		if x < 0 || x >= width || z < 0 || z >= depth {
			return false
		}
		if z < body {
			return true
		}
		if p.Wing == "right" {
			return x >= width-wing
		}
		return x < wing
	}

	d := local()
	top := storey * p.Floors
	runs := map[string][][]cell{}
	for x := range width {
		for z := range depth {
			if !inside(x, z) {
				continue
			}
			n, s, w, e := inside(x, z-1), inside(x, z+1), inside(x-1, z), inside(x+1, z)
			diagonal := inside(x-1, z-1) && inside(x+1, z-1) && inside(x-1, z+1) && inside(x+1, z+1)
			corner := (!n || !s) && (!w || !e) || n && s && w && e && !diagonal
			wall := !n || !s || !w || !e
			for y := 0; y <= top; y++ {
				switch {
				case corner:
					d.set(x, y, z, corners)
				case y == 0 || y%storey == 0 && !wall:
					d.set(x, y, z, floor)
				case wall:
					d.set(x, y, z, walls)
				default:
					d.clear(x, y, z)
				}
			}
			if wall && !corner {
				for i, open := range []bool{!n, !e, !s, !w} {
					if open {
						addToRun(runs, directions[i], cell{x, z})
					}
				}
			}
		}
	}

	for facing, list := range runs {
		for _, run := range list {
			entrance := facing == "south" && run[0].z == body-1
			middle := (len(run) - 1) / 2
			for _, i := range windows(len(run), middle, entrance) {
				for f := range p.Floors {
					if f == 0 && i == middle && entrance {
						continue
					}
					d.set(run[i].x, storey*f+2, run[i].z, glass)
					d.set(run[i].x, storey*f+3, run[i].z, glass)
				}
			}
			if entrance {
				d.entrance(run[middle].x, 1, run[middle].z, door)
			}
		}
	}

	for f := range p.Floors {
		d.set(width/2, storey*f+3, body/2, lantern)
	}
	// The ladder stands in a corner, where no window or door is behind it.
	d.ladder(1, 1, storey*(p.Floors-1), 1)

	gables := []gable{{-1, -1, width, body, width >= body || wing > 0, false}}
	if wing > 0 {
		x1, x2 := -1, wing
		if p.Wing == "right" {
			x1, x2 = width-wing-1, width
		}
		gables = append(gables, gable{x1, (body - 1) / 2, x2, depth, false, true})
	}
	d.gables(top+1, stairs, walls, gables)
	return b.paste(d, p.Facing, p.At[0]-1, p.At[1], p.At[2]-1)
}

// addToRun collects straight pieces of walls. Cells come ordered by x and then by z.
func addToRun(runs map[string][][]cell, facing string, c cell) {
	for i, run := range runs[facing] {
		last := run[len(run)-1]
		if facing == "west" || facing == "east" {
			if last.x == c.x && last.z == c.z-1 {
				runs[facing][i] = append(run, c)
				return
			}
		} else if last.z == c.z && last.x == c.x-1 {
			runs[facing][i] = append(run, c)
			return
		}
	}
	runs[facing] = append(runs[facing], []cell{c})
}

// windows are three blocks apart and symmetric, i is a place between two corners.
// On the wall with the door they start from the door.
func windows(length, middle int, hasDoor bool) []int {
	var out []int
	if hasDoor {
		out = append(out, middle)
		for d := 2; middle-d >= 0 || middle+d < length; d += 3 {
			if middle-d >= 0 {
				out = append(out, middle-d)
			}
			if middle+d < length {
				out = append(out, middle+d)
			}
		}
		return out
	}
	if length < 3 {
		return nil
	}
	// The first place stays free: the ladder of the house may hang there.
	count := (length-3)/3 + 1
	first := (length - 1 - (count-1)*3) / 2
	for i := range count {
		out = append(out, first+i*3)
	}
	return out
}

// entrance is a door to the south. In the game "facing" is where a person looks when entering.
func (b *builder) entrance(x, y, z int, door litematic.Block) {
	for i, half := range []string{"lower", "upper"} {
		b.set(x, y+i, z, doorBlock(door.Name, "north", half))
	}
}

func (b *builder) ladder(x, from, to, z int) {
	for y := from; y <= to; y++ {
		b.set(x, y, z, litematic.Block{Name: "minecraft:ladder", Props: map[string]string{
			"facing": "south", "waterlogged": "false",
		}})
	}
}

// tower stands on At, the middle of its floor. Height includes the roof.
func (b *builder) tower(p Part) error {
	if err := errors.Join(between("radius", p.Radius, 3, 12), between("height", p.Height, 12, 60)); err != nil {
		return err
	}
	materials, err := parseBlocks(p.Walls, p.Trim, p.Roof, p.Door, "glass_pane", "lantern")
	if err != nil {
		return err
	}
	walls, trim, roof, door, glass, lantern := materials[0], materials[1], materials[2], materials[3], materials[4], materials[5]

	r := p.Radius
	var inside func(x, z, r int) bool
	switch p.Shape {
	case "round":
		inside = func(x, z, r int) bool { return float64(x*x+z*z) <= (float64(r)+0.5)*(float64(r)+0.5) }
	case "square":
		inside = func(x, z, r int) bool { return max(abs(x), abs(z)) <= r }
	default:
		return errors.New("unknown shape")
	}

	top := p.Height - 2 // the level of the open platform
	pointed := false
	switch p.Top {
	case "pointed":
		pointed = true
		top = p.Height - min((r+1)*3/2, p.Height/2)
	case "battlements":
	default:
		return errors.New("unknown top")
	}

	d := local()
	// Floors are five blocks apart, the last one is not too close to the top.
	level := func(y int) bool { return y%5 == 0 && y <= top-4 }
	last := 0
	for y := range top {
		if level(y) {
			last = y
		}
		for x := -r; x <= r; x++ {
			for z := -r; z <= r; z++ {
				switch {
				case !inside(x, z, r):
				case level(y):
					d.set(x, y, z, trim)
				case inside(x, z, r-1):
					d.clear(x, y, z)
				default:
					d.set(x, y, z, walls)
				}
			}
		}
	}
	for y := 0; y <= last; y += 5 {
		for _, side := range []cell{{-r, 0}, {r, 0}, {0, r}} {
			if y == 0 && side.z == r {
				d.entrance(0, 1, r, door)
				continue
			}
			d.set(side.x, y+2, side.z, glass)
			d.set(side.x, y+3, side.z, glass)
		}
		if y > 0 {
			d.set(0, y-1, 0, lantern)
		}
	}

	ladderTop := last
	if pointed {
		for y := top; y < p.Height; y++ {
			// It ends with a single block.
			radius := int(math.Round(float64(r+1) * float64(p.Height-1-y) / float64(max(1, p.Height-1-top))))
			for x := -radius; x <= radius; x++ {
				for z := -radius; z <= radius; z++ {
					if inside(x, z, radius) {
						d.set(x, y, z, roof)
					}
				}
			}
		}
	} else {
		ladderTop = top
		for x := -r - 1; x <= r+1; x++ {
			for z := -r - 1; z <= r+1; z++ {
				if !inside(x, z, r+1) {
					continue
				}
				d.set(x, top, z, trim)
				if !inside(x, z, r) && (x+z)%2 == 0 {
					d.set(x, top+1, z, roof)
				}
			}
		}
	}
	d.ladder(0, 1, ladderTop, 1-r)
	return b.paste(d, p.Facing, p.At[0]-r-1, p.At[1], p.At[2]-r-1)
}

// bridge starts at At, the corner with the smallest x and z. Both ends are at the level of the ground.
func (b *builder) bridge(p Part) error {
	if err := errors.Join(
		between("length", p.Length, 9, 60), between("width", p.Width, 4, 9), between("height", p.Height, 2, 15),
	); err != nil {
		return err
	}
	facing := map[string]string{"x": "south", "z": "west"}[p.Along]
	if facing == "" {
		return errors.New("unknown direction")
	}
	materials, err := parseBlocks(p.Block, p.Deck, p.Rail)
	if err != nil {
		return err
	}
	block, deck, rail := materials[0], materials[1], materials[2]

	// Steps are not higher than one block, so people can walk over it.
	rise := min(float64(p.Height), float64(p.Length-1)/3.2)
	d := local()
	for x := range p.Length {
		t := float64(x) / float64(p.Length-1)
		y := int(math.Round(rise * math.Sin(math.Pi*t)))
		under := 0
		if side := (t - 0.5) / 0.4; math.Abs(side) < 1 {
			under = min(y-1, int(math.Round(rise*math.Sqrt(1-side*side))))
		}
		for z := range p.Width {
			edge := z == 0 || z == p.Width-1
			for level := max(under, 0); level < y; level++ {
				d.set(x, level, z, block)
			}
			if !edge {
				d.set(x, y, z, deck)
				continue
			}
			d.set(x, y, z, block)
			d.set(x, y+1, z, rail)
		}
	}
	return b.paste(d, facing, p.At[0], p.At[1], p.At[2])
}
