// Package plan turns a build plan from the model into blocks.
// The format is described in contracts/plan.schema.json.
package plan

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

const (
	maxParts = 60
	maxCoord = 63
	// maxWork is how many times all parts together may set a block.
	maxWork = 2_000_000
)

type Plan struct {
	Name  string `json:"name"`
	Parts []Part `json:"parts"`
}

// Part has the fields of all part types, each type uses only some of them.
type Part struct {
	Type      string `json:"type"`
	From      [3]int `json:"from"`
	To        [3]int `json:"to"`
	Center    [3]int `json:"center"`
	At        [3]int `json:"at"`
	Radius    int    `json:"radius"`
	RadiusY   int    `json:"radiusY"`
	TopRadius int    `json:"topRadius"`
	Height    int    `json:"height"`
	Hollow    bool   `json:"hollow"`
	Block     string `json:"block"`
	Stairs    string `json:"stairs"`
	Fill      string `json:"fill"`
	Facing    string `json:"facing"`

	// House
	Width   int    `json:"width"`
	Depth   int    `json:"depth"`
	Floors  int    `json:"floors"`
	Walls   string `json:"walls"`
	Corners string `json:"corners"`
	Floor   string `json:"floor"`
	Roof    string `json:"roof"`
	Door    string `json:"door"`
	Wing    string `json:"wing"`

	// Tree
	Shape       string `json:"shape"`
	TrunkRadius int    `json:"trunkRadius"`
	CrownRadius int    `json:"crownRadius"`
	Trunk       string `json:"trunk"`
	Leaves      string `json:"leaves"`

	// Fountain, tower and bridge
	Tiers  int    `json:"tiers"`
	Trim   string `json:"trim"`
	Top    string `json:"top"`
	Along  string `json:"along"`
	Length int    `json:"length"`
	Deck   string `json:"deck"`
	Rail   string `json:"rail"`

	// Template: a saved build from the library
	Name      string `json:"name"`
	Repeat    int    `json:"repeat"`
	Materials []Swap `json:"materials"`
}

// Swap replaces one block of a saved build with another.
type Swap struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Blueprint is a finished build. Its smallest corner is at 0, 0, 0.
type Blueprint struct {
	Size   world.Pos
	Blocks map[world.Pos]litematic.Block
	// For Problems: where 0, 0, 0 is in the plan and which part drew each block. Rotate drops them.
	corner world.Pos
	owners map[world.Pos]int
}

func Parse(data []byte) (Plan, error) {
	var p Plan
	err := json.Unmarshal(data, &p)
	return p, err
}

type builder struct {
	blocks map[world.Pos]litematic.Block
	work   int
	// Only in the main drawing: the number of the part that drew a block, from 1.
	owners map[world.Pos]int
	part   int
}

// layer is when a part is drawn. Ready objects go last, or shapes would cut or bury them.
func (p Part) layer() int {
	switch p.Type {
	case "ground":
		return 0
	case "house", "tree", "fountain", "tower", "bridge", "template":
		return 2
	default:
		return 1
	}
}

// Build draws the parts by layers, inside a layer a later part replaces an earlier one. Air removes blocks.
func Build(p Plan) (*Blueprint, error) {
	if len(p.Parts) == 0 || len(p.Parts) > maxParts {
		return nil, fmt.Errorf("expected from 1 to %d parts", maxParts)
	}
	b := &builder{blocks: map[world.Pos]litematic.Block{}, owners: map[world.Pos]int{}}
	order := make([]int, len(p.Parts))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int { return cmp.Compare(p.Parts[i].layer(), p.Parts[j].layer()) })
	for _, i := range order {
		part := p.Parts[i]
		b.part = i + 1
		if err := b.draw(part); err != nil {
			return nil, fmt.Errorf("part %d (%s): %w", i+1, part.Type, err)
		}
		if b.work > maxWork {
			return nil, errors.New("the build is too large")
		}
	}
	if len(b.blocks) == 0 {
		return nil, errors.New("the plan has no blocks")
	}
	b.settle()
	b.connect()
	return b.finish(), nil
}

func (p Part) validate() error {
	for _, point := range [][3]int{p.From, p.To, p.Center, p.At} {
		for _, v := range point {
			if v < 0 || v > maxCoord {
				return fmt.Errorf("coordinate %d is outside of 0..%d", v, maxCoord)
			}
		}
	}
	for _, v := range []int{p.Radius, p.RadiusY, p.TopRadius, p.Height} {
		if v < 0 || v > maxCoord {
			return fmt.Errorf("size %d is outside of 0..%d", v, maxCoord)
		}
	}
	return nil
}

func (b *builder) draw(p Part) error {
	if err := p.validate(); err != nil {
		return err
	}
	switch p.Type {
	case "roof":
		return b.roof(p)
	case "house":
		return b.house(p)
	case "tree":
		return b.tree(p)
	case "fountain":
		return b.fountain(p)
	case "tower":
		return b.tower(p)
	case "bridge":
		return b.bridge(p)
	case "template":
		return b.template(p)
	}
	block, err := litematic.ParseBlock(p.Block)
	if err != nil {
		return err
	}
	switch p.Type {
	case "ground":
		if err := errors.Join(between("width", p.Width, 1, maxCoord+1), between("depth", p.Depth, 1, maxCoord+1)); err != nil {
			return err
		}
		b.box(Part{From: p.At, To: [3]int{p.At[0] + p.Width - 1, p.At[1], p.At[2] + p.Depth - 1}}, block)
	case "box":
		b.box(p, block)
	case "line":
		b.line(p, block)
	case "sphere":
		b.sphere(p, block)
	case "cylinder":
		b.cylinder(p, block)
	case "door":
		return b.door(p, block)
	default:
		return errors.New("unknown type")
	}
	return nil
}

func (b *builder) set(x, y, z int, block litematic.Block) {
	b.work++
	p := world.Pos{X: x, Y: y, Z: z}
	if block.Name == litematic.Air {
		delete(b.blocks, p)
		delete(b.owners, p)
		return
	}
	b.blocks[p] = block
	if b.owners != nil {
		b.owners[p] = b.part
	}
}

func (b *builder) box(p Part, block litematic.Block) {
	lo, hi := corners(p.From, p.To)
	block = withDefaults(block, longestAxis(lo, hi))
	for x := lo[0]; x <= hi[0]; x++ {
		for y := lo[1]; y <= hi[1]; y++ {
			for z := lo[2]; z <= hi[2]; z++ {
				inside := x > lo[0] && x < hi[0] && y > lo[1] && y < hi[1] && z > lo[2] && z < hi[2]
				if !p.Hollow || !inside {
					b.set(x, y, z, block)
				}
			}
		}
	}
}

func (b *builder) line(p Part, block litematic.Block) {
	steps := 0
	var delta [3]int
	for i := range 3 {
		delta[i] = p.To[i] - p.From[i]
		steps = max(steps, delta[i], -delta[i])
	}
	lo, hi := corners(p.From, p.To)
	block = withDefaults(block, longestAxis(lo, hi))
	limit := (float64(p.Radius) + 0.25) * (float64(p.Radius) + 0.25)
	for s := 0; s <= steps; s++ {
		var c [3]int
		for i := range 3 {
			c[i] = p.From[i]
			if steps > 0 {
				c[i] += roundDiv(delta[i]*s, steps)
			}
		}
		for dx := -p.Radius; dx <= p.Radius; dx++ {
			for dy := -p.Radius; dy <= p.Radius; dy++ {
				for dz := -p.Radius; dz <= p.Radius; dz++ {
					if float64(dx*dx+dy*dy+dz*dz) <= limit {
						b.set(c[0]+dx, c[1]+dy, c[2]+dz, block)
					}
				}
			}
		}
	}
}

func (b *builder) sphere(p Part, block litematic.Block) {
	block = withDefaults(block, "y")
	r, ry := float64(p.Radius)+0.5, float64(p.RadiusY)+0.5
	inside := func(x, y, z int) bool {
		return float64(x*x+z*z)/(r*r)+float64(y*y)/(ry*ry) <= 1
	}
	for x := -p.Radius; x <= p.Radius; x++ {
		for y := -p.RadiusY; y <= p.RadiusY; y++ {
			for z := -p.Radius; z <= p.Radius; z++ {
				if !inside(x, y, z) {
					continue
				}
				// The shape is symmetric, so it is enough to look outwards.
				deep := inside(abs(x)+1, y, z) && inside(x, abs(y)+1, z) && inside(x, y, abs(z)+1)
				if !p.Hollow || !deep {
					b.set(p.Center[0]+x, p.Center[1]+y, p.Center[2]+z, block)
				}
			}
		}
	}
}

// cylinder grows up from its center. With another radius at the top it becomes a cone.
func (b *builder) cylinder(p Part, block litematic.Block) {
	block = withDefaults(block, "y")
	for y := range p.Height {
		r := float64(p.Radius)
		if p.Height > 1 {
			r += float64(p.TopRadius-p.Radius) * float64(y) / float64(p.Height-1)
		}
		inside := func(x, z int) bool { return float64(x*x+z*z) <= (r+0.4)*(r+0.4) }
		for x := -int(r + 1); x <= int(r+1); x++ {
			for z := -int(r + 1); z <= int(r+1); z++ {
				deep := inside(abs(x)+1, z) && inside(x, abs(z)+1)
				if inside(x, z) && (!p.Hollow || !deep) {
					b.set(p.Center[0]+x, p.Center[1]+y, p.Center[2]+z, block)
				}
			}
		}
	}
}

// roof is a gable roof over the rectangle. The ridge goes along the longer side.
func (b *builder) roof(p Part) error {
	stairs, err := litematic.ParseBlock(p.Stairs)
	if err != nil {
		return err
	}
	fill, err := litematic.ParseBlock(p.Fill)
	if err != nil {
		return err
	}
	lo, hi := corners(p.From, p.To)
	b.gables(lo[1], stairs, fill, []gable{{lo[0], lo[2], hi[0], hi[2], hi[0]-lo[0] >= hi[2]-lo[2], false}})
	return nil
}

// gable is one part of a roof. The ridge goes along x or z.
type gable struct {
	x1, z1, x2, z2 int
	alongX         bool
	// joined means that the end with the smallest coordinate is inside another gable and needs no wall.
	joined bool
}

// gables draws a roof of one or more crossing gables: every place belongs to the highest one.
func (b *builder) gables(y int, stairs, fill litematic.Block, list []gable) {
	type place struct {
		height int
		block  litematic.Block
		end    bool
	}
	places := map[cell]place{}
	for _, g := range list {
		for x := g.x1; x <= g.x2; x++ {
			for z := g.z1; z <= g.z2; z++ {
				left, right, start, end := z-g.z1, g.z2-z, x == g.x1, x == g.x2
				low, high, axis := "south", "north", "x" // stairs face the side they go up to
				if !g.alongX {
					left, right, start, end = x-g.x1, g.x2-x, z == g.z1, z == g.z2
					low, high, axis = "east", "west", "z"
				}
				facing := low
				if left > right {
					facing = high
				}
				at := place{min(left, right), litematic.Block{Name: stairs.Name, Props: map[string]string{
					"facing": facing, "half": "bottom", "shape": "straight", "waterlogged": "false",
				}}, start && !g.joined || end}
				if left == right {
					at.block = withDefaults(litematic.Block{Name: fill.Name, Props: fill.Props}, axis)
				}
				if old, ok := places[cell{x, z}]; !ok || at.height > old.height {
					places[cell{x, z}] = at
				}
			}
		}
	}
	for c, at := range places {
		b.set(c.x, y+at.height, c.z, at.block)
		for level := 0; at.end && level < at.height; level++ {
			b.set(c.x, y+level, c.z, fill)
		}
	}
}

func (b *builder) door(p Part, block litematic.Block) error {
	if !slices.Contains(directions, p.Facing) {
		return errors.New("unknown facing")
	}
	for i, half := range []string{"lower", "upper"} {
		b.set(p.At[0], p.At[1]+i, p.At[2], doorBlock(block.Name, p.Facing, half))
	}
	return nil
}

func doorBlock(name, facing, half string) litematic.Block {
	return litematic.Block{Name: name, Props: map[string]string{
		"facing": facing, "half": half, "hinge": "left", "open": "false", "powered": "false",
	}}
}

// withDefaults adds the states that matter for the look or for the game.
func withDefaults(block litematic.Block, axis string) litematic.Block {
	if len(block.Props) > 0 {
		return block
	}
	name := strings.TrimPrefix(block.Name, "minecraft:")
	has := func(suffix string) bool { return strings.HasSuffix(name, suffix) }
	switch {
	case has("_log"), has("_wood"), name == "quartz_pillar", name == "hay_block":
		block.Props = map[string]string{"axis": axis}
	case has("_leaves"):
		// Otherwise leaves far from a log would disappear in the game.
		block.Props = map[string]string{"distance": "7", "persistent": "true", "waterlogged": "false"}
	case has("_slab"):
		block.Props = map[string]string{"type": "bottom", "waterlogged": "false"}
	case has("_stairs"):
		block.Props = map[string]string{"facing": "north", "half": "bottom", "shape": "straight", "waterlogged": "false"}
	case name == "grass_block", name == "podzol":
		block.Props = map[string]string{"snowy": "false"}
	}
	return block
}

// directions go clockwise.
var directions = []string{"north", "east", "south", "west"}

var offsets = map[string]world.Pos{"north": {Z: -1}, "east": {X: 1}, "south": {Z: 1}, "west": {X: -1}}

func isPane(name string) bool {
	return strings.HasSuffix(name, "_pane") || name == "minecraft:iron_bars"
}
func isFence(name string) bool { return strings.HasSuffix(name, "_fence") }

// connect joins fences and panes with their neighbours and hangs lanterns under blocks.
func (b *builder) connect() {
	for p, block := range b.blocks {
		switch {
		case isPane(block.Name), isFence(block.Name):
			props := map[string]string{"waterlogged": "false"}
			for _, dir := range directions {
				next := b.blocks[world.Pos{X: p.X + offsets[dir].X, Y: p.Y, Z: p.Z + offsets[dir].Z}].Name
				same := isPane(block.Name) && isPane(next) || isFence(block.Name) && isFence(next)
				props[dir] = fmt.Sprint(same || isFullCube(next))
			}
			b.blocks[p] = litematic.Block{Name: block.Name, Props: props}
		case block.Name == "minecraft:lantern":
			_, below := b.blocks[world.Pos{X: p.X, Y: p.Y - 1, Z: p.Z}]
			_, above := b.blocks[world.Pos{X: p.X, Y: p.Y + 1, Z: p.Z}]
			b.blocks[p] = litematic.Block{Name: block.Name, Props: map[string]string{
				"hanging": fmt.Sprint(above && !below), "waterlogged": "false",
			}}
		}
	}
}

func isFullCube(name string) bool {
	if name == "" {
		return false
	}
	for _, part := range []string{
		"_pane", "iron_bars", "_fence", "_stairs", "_slab", "_door", "_leaves", "lantern", "torch", "campfire", "water", "lava", "dirt_path",
	} {
		if strings.HasSuffix(name, part) && name != "minecraft:sea_lantern" {
			return false
		}
	}
	return true
}

func (b *builder) finish() *Blueprint {
	lo, hi := world.Pos{X: 1 << 30, Y: 1 << 30, Z: 1 << 30}, world.Pos{X: -1 << 30, Y: -1 << 30, Z: -1 << 30}
	for p := range b.blocks {
		lo = world.Pos{X: min(lo.X, p.X), Y: min(lo.Y, p.Y), Z: min(lo.Z, p.Z)}
		hi = world.Pos{X: max(hi.X, p.X), Y: max(hi.Y, p.Y), Z: max(hi.Z, p.Z)}
	}
	out := &Blueprint{
		Size:   world.Pos{X: hi.X - lo.X + 1, Y: hi.Y - lo.Y + 1, Z: hi.Z - lo.Z + 1},
		Blocks: make(map[world.Pos]litematic.Block, len(b.blocks)),
		corner: lo,
		owners: make(map[world.Pos]int, len(b.blocks)),
	}
	for p, block := range b.blocks {
		moved := world.Pos{X: p.X - lo.X, Y: p.Y - lo.Y, Z: p.Z - lo.Z}
		out.Blocks[moved] = block
		out.owners[moved] = b.owners[p]
	}
	return out
}

// Rotate turns the build clockwise, as seen from above, by 90 degrees the given number of times.
func (bp *Blueprint) Rotate(times int) *Blueprint {
	for range times & 3 {
		next := &Blueprint{
			Size:   world.Pos{X: bp.Size.Z, Y: bp.Size.Y, Z: bp.Size.X},
			Blocks: make(map[world.Pos]litematic.Block, len(bp.Blocks)),
		}
		for p, block := range bp.Blocks {
			next.Blocks[world.Pos{X: bp.Size.Z - 1 - p.Z, Y: p.Y, Z: p.X}] = rotate(block)
		}
		bp = next
	}
	return bp
}

func rotate(block litematic.Block) litematic.Block {
	props := maps.Clone(block.Props)
	if i := slices.Index(directions, props["facing"]); i >= 0 {
		props["facing"] = directions[(i+1)%4]
	}
	switch props["axis"] {
	case "x":
		props["axis"] = "z"
	case "z":
		props["axis"] = "x"
	}
	for i, dir := range directions {
		if value, ok := block.Props[dir]; ok {
			props[directions[(i+1)%4]] = value
		}
	}
	return litematic.Block{Name: block.Name, Props: props}
}

// Preview is the blueprint for the client: Blocks holds x, y, z and a palette index one after another.
type Preview struct {
	Size    [3]int   `json:"size"`
	Palette []string `json:"palette"`
	Blocks  []int    `json:"blocks"`
}

func (bp *Blueprint) Preview() Preview {
	out := Preview{Size: [3]int{bp.Size.X, bp.Size.Y, bp.Size.Z}, Palette: []string{litematic.Air}}
	index := map[string]int{}
	positions := slices.SortedFunc(maps.Keys(bp.Blocks), func(a, b world.Pos) int {
		return cmp.Or(cmp.Compare(a.Y, b.Y), cmp.Compare(a.Z, b.Z), cmp.Compare(a.X, b.X))
	})
	for _, p := range positions {
		key := bp.Blocks[p].Key()
		if key == litematic.Air {
			continue // somebody has removed this block of a placed build
		}
		id, ok := index[key]
		if !ok {
			id = len(out.Palette)
			index[key] = id
			out.Palette = append(out.Palette, key)
		}
		out.Blocks = append(out.Blocks, p.X, p.Y, p.Z, id)
	}
	return out
}

func corners(a, b [3]int) (lo, hi [3]int) {
	for i := range 3 {
		lo[i], hi[i] = min(a[i], b[i]), max(a[i], b[i])
	}
	return lo, hi
}

// longestAxis is the direction of logs. A log cabin wall still has vertical logs.
func longestAxis(lo, hi [3]int) string {
	x, y, z := hi[0]-lo[0], hi[1]-lo[1], hi[2]-lo[2]
	if x > y && z == 0 && y == 0 || x > max(y, z)*2 {
		return "x"
	}
	if z > y && x == 0 && y == 0 || z > max(x, y)*2 {
		return "z"
	}
	return "y"
}

func roundDiv(a, b int) int {
	if a < 0 {
		return -roundDiv(-a, b)
	}
	return (2*a + b) / (2 * b)
}

func abs(v int) int { return max(v, -v) }
