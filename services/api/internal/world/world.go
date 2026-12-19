// Package world splits .litematic regions into project chunks.
package world

import (
	"encoding/binary"
	"errors"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/nbt"
)

const (
	maxChunks  = 32768 // 256 MB in memory
	maxPalette = 1 << 16
)

type Pos struct{ X, Y, Z int }

type ChunkPos struct{ CX, CY, CZ int }

// Chunk is a 16x16x16 section of indices into the map palette.
type Chunk [4096]uint16

// Bytes returns the database and wire format: uint16 little-endian.
func (c *Chunk) Bytes() []byte {
	out := make([]byte, 0, len(c)*2)
	for _, v := range c {
		out = binary.LittleEndian.AppendUint16(out, v)
	}
	return out
}

// ParseChunk is the opposite of Bytes. Nil is an empty section.
func ParseChunk(data []byte) *Chunk {
	c := new(Chunk)
	for i := range len(data) / 2 {
		c[i] = binary.LittleEndian.Uint16(data[i*2:])
	}
	return c
}

type Entity struct {
	X, Y, Z float64
	NBT     []byte
}

type World struct {
	Palette       []string
	Chunks        map[ChunkPos]*Chunk
	BlockEntities map[Pos][]byte
	Entities      []Entity
}

// Locate converts block coordinates to a chunk and an index inside it.
// Shifting a negative number right rounds down, as needed: -1 >> 4 == -1.
func Locate(p Pos) (ChunkPos, int) {
	return ChunkPos{p.X >> 4, p.Y >> 4, p.Z >> 4}, (p.Y&15)<<8 | (p.Z&15)<<4 | p.X&15
}

// At returns a palette index, 0 is air.
func (w *World) At(p Pos) uint16 {
	cp, i := Locate(p)
	if c := w.Chunks[cp]; c != nil {
		return c[i]
	}
	return 0
}

// Build merges all regions into one world. Where they overlap, a block wins over air,
// and the later region wins between two blocks.
func Build(file *litematic.File) (*World, error) {
	w := &World{
		Palette:       []string{litematic.Air},
		Chunks:        map[ChunkPos]*Chunk{},
		BlockEntities: map[Pos][]byte{},
	}
	index := map[string]uint16{litematic.Air: 0}
	for i := range file.Regions {
		if err := w.addRegion(&file.Regions[i], index); err != nil {
			return nil, err
		}
	}
	return w, nil
}

func (w *World) addRegion(r *litematic.Region, index map[string]uint16) error {
	// Region palette index -> map palette index.
	remap := make([]uint16, len(r.Palette))
	for i, key := range r.Palette {
		id, ok := index[key]
		if !ok {
			if len(w.Palette) == maxPalette {
				return errors.New("too many different block states")
			}
			id = uint16(len(w.Palette))
			index[key] = id
			w.Palette = append(w.Palette, key)
		}
		remap[i] = id
	}

	// Neighbouring blocks are usually in the same chunk, so remember the last one.
	var lastPos ChunkPos
	var last *Chunk
	i := 0
	for y := range r.Size.Y {
		for z := range r.Size.Z {
			for x := range r.Size.X {
				state := r.State(i)
				i++
				if state >= len(remap) {
					return errors.New("block refers outside the palette")
				}
				id := remap[state]
				if id == 0 {
					continue
				}
				p := Pos{r.Min.X + x, r.Min.Y + y, r.Min.Z + z}
				cp, at := Locate(p)
				if last == nil || cp != lastPos {
					last, lastPos = w.Chunks[cp], cp
					if last == nil {
						if len(w.Chunks) == maxChunks {
							return errors.New("build takes too many chunks")
						}
						last = new(Chunk)
						w.Chunks[cp] = last
					}
				}
				if last[at] != 0 {
					delete(w.BlockEntities, p) // contents of the overwritten block
				}
				last[at] = id
			}
		}
	}

	for _, c := range r.BlockEntities {
		x, ok1 := nbt.Get[int32](c, "x")
		y, ok2 := nbt.Get[int32](c, "y")
		z, ok3 := nbt.Get[int32](c, "z")
		p := Pos{int(x), int(y), int(z)} // relative to the minimum corner
		if !ok1 || !ok2 || !ok3 || p.X < 0 || p.Y < 0 || p.Z < 0 ||
			p.X >= r.Size.X || p.Y >= r.Size.Y || p.Z >= r.Size.Z {
			continue
		}
		if remap[r.State(r.Index(p.X, p.Y, p.Z))] == 0 {
			continue // there is no block to attach this data to
		}
		w.BlockEntities[Pos{r.Min.X + p.X, r.Min.Y + p.Y, r.Min.Z + p.Z}] = c.Document()
	}
	for _, c := range r.Entities {
		list, _ := nbt.Get[nbt.List](c, "Pos")
		var v [3]float64
		ok := len(list) == 3
		for i := 0; ok && i < 3; i++ {
			v[i], ok = list[i].(float64)
		}
		if !ok {
			continue
		}
		// Unlike blocks, Litematica stores entities relative to Position, not the minimum corner.
		w.Entities = append(w.Entities, Entity{
			X: float64(r.Pos.X) + v[0], Y: float64(r.Pos.Y) + v[1], Z: float64(r.Pos.Z) + v[2],
			NBT: c.Document(),
		})
	}
	return nil
}
