// Package library holds saved builds that the model may place whole, with other materials and a repeated part
// to make them longer or higher. The files and their descriptions are in builds/, see builds/README.md.
package library

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

//go:embed builds
var files embed.FS

// MaxSize is the largest side of a saved build, as in docs/builds.md.
const MaxSize = 45

// Repeat is a slice of the build that can be copied to make it longer or higher. From and To are inclusive,
// counted from the smallest corner of the build as it is saved: the door faces south.
type Repeat struct {
	Axis string `json:"axis"`
	From int    `json:"from"`
	To   int    `json:"to"`
	// How many extra copies the model may ask for.
	Max int `json:"max"`
}

// Entry is what the model learns about a build.
type Entry struct {
	Name        string `json:"name"`
	File        string `json:"file"`
	Description string `json:"description"`
	// Words to find the build by, in any language.
	Tags []string `json:"tags"`
	// Blocks that may be replaced by others, without "minecraft:".
	Materials []string `json:"materials"`
	Repeat    *Repeat  `json:"repeat,omitempty"`
	// A stand-in made by code, until real builds are added.
	Sample bool `json:"sample,omitempty"`
	// Width along x, height and depth along z. Filled when the file is read.
	Size [3]int `json:"size"`
}

// Build is a saved build with its blocks, the smallest corner at 0, 0, 0. Air is left out.
type Build struct {
	Entry
	Blocks map[world.Pos]litematic.Block
}

var load = sync.OnceValues(func() (map[string]*Build, error) { return read(files, "builds") })

// All lists the builds by name.
func All() ([]Entry, error) {
	builds, err := load()
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(builds))
	for _, b := range builds {
		out = append(out, b.Entry)
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Get returns a build. An unknown name gets an error with the known ones, the model may fix it.
func Get(name string) (*Build, error) {
	builds, err := load()
	if err != nil {
		return nil, err
	}
	if b, ok := builds[name]; ok {
		return b, nil
	}
	names := make([]string, 0, len(builds))
	for n := range builds {
		names = append(names, n)
	}
	slices.Sort(names)
	return nil, fmt.Errorf("unknown saved build %q, there are: %s", name, strings.Join(names, ", "))
}

func read(fsys embed.FS, dir string) (map[string]*Build, error) {
	data, err := fsys.ReadFile(path.Join(dir, "library.json"))
	if err != nil {
		return nil, err
	}
	var entries []Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("library.json: %w", err)
	}
	builds := map[string]*Build{}
	for _, e := range entries {
		file, err := fsys.ReadFile(path.Join(dir, e.File))
		if err != nil {
			return nil, err
		}
		b, err := parse(e, file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name, err)
		}
		if _, ok := builds[e.Name]; ok {
			return nil, fmt.Errorf("%s: the name is used twice", e.Name)
		}
		builds[e.Name] = b
	}
	return builds, nil
}

func parse(e Entry, data []byte) (*Build, error) {
	file, err := litematic.Decode(data)
	if err != nil {
		return nil, err
	}
	w, err := world.Build(file)
	if err != nil {
		return nil, err
	}
	palette := make([]litematic.Block, len(w.Palette))
	for i, key := range w.Palette {
		if palette[i], err = litematic.ParseBlock(key); err != nil {
			return nil, err
		}
	}
	lo, hi := world.Pos{X: 1 << 30, Y: 1 << 30, Z: 1 << 30}, world.Pos{X: -1 << 30, Y: -1 << 30, Z: -1 << 30}
	blocks := map[world.Pos]litematic.Block{}
	for cp, c := range w.Chunks {
		for i, id := range c {
			if id == 0 {
				continue
			}
			p := world.Pos{X: cp.CX<<4 + i&15, Y: cp.CY<<4 + i>>8, Z: cp.CZ<<4 + i>>4&15}
			blocks[p] = palette[id]
			lo = world.Pos{X: min(lo.X, p.X), Y: min(lo.Y, p.Y), Z: min(lo.Z, p.Z)}
			hi = world.Pos{X: max(hi.X, p.X), Y: max(hi.Y, p.Y), Z: max(hi.Z, p.Z)}
		}
	}
	if len(blocks) == 0 {
		return nil, errors.New("the file has no blocks")
	}
	b := &Build{Entry: e, Blocks: make(map[world.Pos]litematic.Block, len(blocks))}
	for p, block := range blocks {
		b.Blocks[world.Pos{X: p.X - lo.X, Y: p.Y - lo.Y, Z: p.Z - lo.Z}] = block
	}
	b.Size = [3]int{hi.X - lo.X + 1, hi.Y - lo.Y + 1, hi.Z - lo.Z + 1}
	if max(b.Size[0], b.Size[1], b.Size[2]) > MaxSize {
		return nil, fmt.Errorf("the build is %v, more than %d blocks on a side", b.Size, MaxSize)
	}
	if r := e.Repeat; r != nil {
		axis := strings.Index("xyz", r.Axis)
		if len(r.Axis) != 1 || axis < 0 || r.From < 0 || r.From > r.To || r.To >= b.Size[axis] || r.Max < 1 {
			return nil, fmt.Errorf("bad repeat %+v for size %v", *r, b.Size)
		}
	}
	used := map[string]bool{}
	for _, block := range b.Blocks {
		used[strings.TrimPrefix(block.Name, "minecraft:")] = true
	}
	for _, m := range e.Materials {
		if !used[m] {
			return nil, fmt.Errorf("material %s is not in the build", m)
		}
	}
	return b, nil
}

// Index returns 0, 1 or 2 for x, y or z.
func (r Repeat) Index() int { return strings.Index("xyz", r.Axis) }
