package plan

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/evyz/litematic-ai/services/api/internal/library"
	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

const maxSwaps = 8

// template places a saved build: At is its corner with the smallest x and z, Facing is the side of its door.
// Repeat copies the repeated slice that many more times, Materials replace its blocks.
func (b *builder) template(p Part) error {
	build, err := library.Get(p.Name)
	if err != nil {
		return err
	}
	t := saved{build}
	facing := p.Facing
	if facing == "" {
		facing = "south"
	}
	swaps, err := t.swaps(p.Materials)
	if err != nil {
		return err
	}
	r := t.Repeat
	if r == nil && p.Repeat != 0 {
		return fmt.Errorf("%s has nothing to repeat, repeat must be 0", t.Name)
	}
	if r != nil {
		if err := between("repeat", p.Repeat, 0, r.Max); err != nil {
			return err
		}
	}
	d := local()
	for pos, block := range t.Blocks {
		if s, ok := swaps[block.Name]; ok {
			block = litematic.Block{Name: s, Props: block.Props}
		}
		if r == nil {
			d.set(pos.X, pos.Y, pos.Z, block)
			continue
		}
		axis, length := r.Index(), r.To-r.From+1
		v := coord(pos, axis)
		switch {
		case v > r.To:
			d.setAt(shift(pos, axis, p.Repeat*length), block)
		case v >= r.From:
			for k := range p.Repeat + 1 {
				d.setAt(shift(pos, axis, k*length), block)
			}
		default:
			d.setAt(pos, block)
		}
	}
	if r != nil && t.Size[r.Index()]+p.Repeat*(r.To-r.From+1) > maxCoord+1 {
		return fmt.Errorf("with repeat %d the build is longer than %d blocks", p.Repeat, maxCoord+1)
	}
	return b.paste(d, facing, p.At[0], p.At[1], p.At[2])
}

type saved struct{ *library.Build }

func (t saved) swaps(list []Swap) (map[string]string, error) {
	if len(list) > maxSwaps {
		return nil, fmt.Errorf("at most %d materials can be replaced", maxSwaps)
	}
	out := map[string]string{}
	for _, s := range list {
		if !slices.Contains(t.Materials, s.From) {
			return nil, fmt.Errorf("%s cannot be replaced in %s, only %s", s.From, t.Name, strings.Join(t.Materials, ", "))
		}
		if strings.HasSuffix(s.From, "_stairs") != strings.HasSuffix(s.To, "_stairs") {
			return nil, fmt.Errorf("replace %s with stairs only if it is stairs", s.From)
		}
		to, err := litematic.ParseBlock(s.To)
		if err != nil || len(to.Props) > 0 {
			return nil, errors.Join(fmt.Errorf("invalid block %q", s.To), err)
		}
		out["minecraft:"+s.From] = to.Name
	}
	return out, nil
}

func (b *builder) setAt(p world.Pos, block litematic.Block) { b.set(p.X, p.Y, p.Z, block) }

func coord(p world.Pos, axis int) int { return [3]int{p.X, p.Y, p.Z}[axis] }

func shift(p world.Pos, axis, by int) world.Pos {
	switch axis {
	case 0:
		p.X += by
	case 1:
		p.Y += by
	default:
		p.Z += by
	}
	return p
}
