// Package edit changes blocks inside a selection, similar to //set and //replace in WorldEdit.
package edit

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

const (
	MaxSections = 4096 // for example 256x256x256 blocks
	maxRules    = 50
	maxCoord    = 30_000_000
	maxPalette  = 1 << 16
	anyBlock    = "*"
)

// Request comes from the client and is kept in the history as is.
type Request struct {
	// fill sets every position to Block, replace applies Rules, place adds a generated build.
	Type string `json:"type"`
	// Two opposite corners, both inclusive.
	From  [3]int `json:"from"`
	To    [3]int `json:"to"`
	Block string `json:"block,omitempty"`
	Rules []Rule `json:"rules,omitempty"`
	// Name of the generated build, only for the history.
	Name string `json:"name,omitempty"`
}

// Rule replaces From with To. From may be "*", which is any block except air. A name without
// properties matches all states, with properties only the states that have them.
type Rule struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type Operation struct {
	Min, Max world.Pos
	rules    []rule
	// place is used instead of rules: exact blocks by section and index, other positions stay.
	place map[world.ChunkPos]map[int]string
}

// Place puts ready blocks on the map. Their coordinates are relative to at.
func Place(name string, at, size world.Pos, blocks map[world.Pos]litematic.Block) (Request, *Operation, error) {
	request := Request{
		Type: "place", Name: name,
		From: [3]int{at.X, at.Y, at.Z},
		To:   [3]int{at.X + size.X - 1, at.Y + size.Y - 1, at.Z + size.Z - 1},
	}
	op, err := request.area()
	if err != nil {
		return request, nil, err
	}
	op.place = map[world.ChunkPos]map[int]string{}
	for p, block := range blocks {
		pos, i := world.Locate(world.Pos{X: at.X + p.X, Y: at.Y + p.Y, Z: at.Z + p.Z})
		if op.place[pos] == nil {
			op.place[pos] = map[int]string{}
		}
		op.place[pos][i] = block.Key()
	}
	return request, op, nil
}

type rule struct {
	everything bool // air too
	anyBlock   bool
	from, to   litematic.Block
}

// area checks the corners.
func (r Request) area() (*Operation, error) {
	op := &Operation{
		Min: world.Pos{X: min(r.From[0], r.To[0]), Y: min(r.From[1], r.To[1]), Z: min(r.From[2], r.To[2])},
		Max: world.Pos{X: max(r.From[0], r.To[0]), Y: max(r.From[1], r.To[1]), Z: max(r.From[2], r.To[2])},
	}
	for i := range 3 {
		if max(r.From[i], r.To[i]) > maxCoord || min(r.From[i], r.To[i]) < -maxCoord {
			return nil, errors.New("selection is outside of the world")
		}
	}
	lo, hi := op.Chunks()
	// Each side is checked first, so the product cannot overflow.
	dx, dy, dz := hi.CX-lo.CX+1, hi.CY-lo.CY+1, hi.CZ-lo.CZ+1
	if max(dx, dy, dz) > MaxSections || dx*dy*dz > MaxSections {
		return nil, errors.New("selection is too large")
	}
	return op, nil
}

func (r Request) Compile() (*Operation, error) {
	op, err := r.area()
	if err != nil {
		return nil, err
	}
	switch r.Type {
	case "fill":
		to, err := litematic.ParseBlock(r.Block)
		if err != nil {
			return nil, err
		}
		op.rules = []rule{{everything: true, to: to}}
	case "replace":
		if len(r.Rules) == 0 || len(r.Rules) > maxRules {
			return nil, fmt.Errorf("expected from 1 to %d rules", maxRules)
		}
		for _, item := range r.Rules {
			to, err := litematic.ParseBlock(item.To)
			if err != nil {
				return nil, err
			}
			if item.From == anyBlock {
				op.rules = append(op.rules, rule{anyBlock: true, to: to})
				continue
			}
			from, err := litematic.ParseBlock(item.From)
			if err != nil {
				return nil, err
			}
			op.rules = append(op.rules, rule{from: from, to: to})
		}
	default:
		return nil, errors.New("unknown edit type")
	}
	return op, nil
}

// Chunks returns the corner sections of the selection, both inclusive.
func (op *Operation) Chunks() (lo, hi world.ChunkPos) {
	lo, _ = world.Locate(op.Min)
	hi, _ = world.Locate(op.Max)
	return lo, hi
}

func (r rule) matches(b litematic.Block) bool {
	if r.everything {
		return true
	}
	if r.anyBlock {
		return b.Name != litematic.Air
	}
	if b.Name != r.from.Name {
		return false
	}
	for key, value := range r.from.Props {
		if b.Props[key] != value {
			return false
		}
	}
	return true
}

// result applies the first rule that matches, so "a to b, b to a" swaps two blocks.
func (op *Operation) result(b litematic.Block) litematic.Block {
	for _, r := range op.rules {
		if !r.matches(b) {
			continue
		}
		// oak_stairs to spruce_stairs keeps the direction, unless the rule sets its own state.
		if len(r.to.Props) == 0 && !r.everything && family(b.Name) != "" && family(b.Name) == family(r.to.Name) {
			return litematic.Block{Name: r.to.Name, Props: maps.Clone(b.Props)}
		}
		return r.to
	}
	return b
}

var (
	shapes = regexp.MustCompile(
		`_(stairs|slab|wall|fence|fence_gate|door|trapdoor|button|pressure_plate|leaves|pane|bed|candle|sign|wall_sign)$`)
	pillars = regexp.MustCompile(`_(log|wood|hyphae)$|(crimson|warped)_stem$`)
)

// family groups blocks that have the same properties.
func family(name string) string {
	if pillars.MatchString(name) {
		return "pillar"
	}
	return shapes.FindString(name)
}

// Palette gives numbers to block states. New ones go to the end.
type Palette struct {
	Keys  []string
	index map[string]uint16
}

func NewPalette(keys []string) *Palette {
	p := &Palette{Keys: keys, index: make(map[string]uint16, len(keys))}
	for i, key := range keys {
		p.index[key] = uint16(i)
	}
	return p
}

func (p *Palette) id(key string) (uint16, error) {
	if id, ok := p.index[key]; ok {
		return id, nil
	}
	if len(p.Keys) == maxPalette {
		return 0, errors.New("too many different block states")
	}
	id := uint16(len(p.Keys))
	p.Keys = append(p.Keys, key)
	p.index[key] = id
	return id, nil
}

// Name returns the block name without properties.
func (p *Palette) Name(id uint16) string {
	b, _ := litematic.ParseBlock(p.Keys[id])
	return b.Name
}

// Applier runs an operation over sections and remembers what each palette entry turns into.
type Applier struct {
	op      *Operation
	palette *Palette
	results map[uint16]uint16
}

func NewApplier(op *Operation, palette *Palette) *Applier {
	return &Applier{op, palette, map[uint16]uint16{}}
}

func (a *Applier) result(id uint16) (uint16, error) {
	if out, ok := a.results[id]; ok {
		return out, nil
	}
	if int(id) >= len(a.palette.Keys) {
		return 0, errors.New("block refers outside the palette")
	}
	b, err := litematic.ParseBlock(a.palette.Keys[id])
	if err != nil {
		return 0, err
	}
	out, err := a.palette.id(a.op.result(b).Key())
	if err != nil {
		return 0, err
	}
	a.results[id] = out
	return out, nil
}

// ChangesAir tells whether sections without blocks matter too.
func (a *Applier) ChangesAir() (bool, error) {
	if a.op.place != nil {
		return true, nil
	}
	out, err := a.result(0)
	return out != 0, err
}

// Apply changes the part of a section inside the selection and returns the number of changed blocks.
func (a *Applier) Apply(pos world.ChunkPos, c *world.Chunk) (int, error) {
	if a.op.place != nil {
		return a.place(pos, c)
	}
	x0, x1 := overlap(a.op.Min.X, a.op.Max.X, pos.CX)
	y0, y1 := overlap(a.op.Min.Y, a.op.Max.Y, pos.CY)
	z0, z1 := overlap(a.op.Min.Z, a.op.Max.Z, pos.CZ)
	changed := 0
	for y := y0; y <= y1; y++ {
		for z := z0; z <= z1; z++ {
			for x := x0; x <= x1; x++ {
				i := y<<8 | z<<4 | x
				id, err := a.result(c[i])
				if err != nil {
					return 0, err
				}
				if id != c[i] {
					c[i] = id
					changed++
				}
			}
		}
	}
	return changed, nil
}

func (a *Applier) place(pos world.ChunkPos, c *world.Chunk) (int, error) {
	changed := 0
	blocks := a.op.place[pos]
	// Sorted, so that new palette entries always get the same numbers.
	for _, i := range slices.Sorted(maps.Keys(blocks)) {
		id, err := a.palette.id(blocks[i])
		if err != nil {
			return 0, err
		}
		if c[i] != id {
			c[i] = id
			changed++
		}
	}
	return changed, nil
}

// overlap cuts a selected range to local coordinates of one section.
func overlap(lo, hi, chunk int) (int, int) {
	return max(lo-chunk<<4, 0), min(hi-chunk<<4, 15)
}
