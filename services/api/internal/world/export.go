package world

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"math/bits"
	"time"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/nbt"
)

// MaxExportVolume is in blocks, including air. The importer has the same limit.
const MaxExportVolume = 64 << 20

type ExportInfo struct {
	Name string
	// Source is the imported file: the new one keeps its format version, author and dates.
	Source   *litematic.File
	Modified time.Time
}

// Export builds a .litematic with one region around all blocks.
// Positions stay the same, so the new file can be placed exactly over the old one.
func Export(w *World, info ExportInfo) ([]byte, error) {
	lo, hi, total := w.bounds()
	if total == 0 {
		return nil, errors.New("the project has no blocks")
	}
	sx, sy, sz := hi.X-lo.X+1, hi.Y-lo.Y+1, hi.Z-lo.Z+1
	if sx > MaxExportVolume/sy/sz {
		return nil, errors.New("the build is too large to export")
	}
	volume := sx * sy * sz

	palette, remap, err := w.usedPalette()
	if err != nil {
		return nil, err
	}
	width := max(2, bits.Len(uint(len(palette)-1)))
	longs := make([]uint64, (volume*width+63)/64)
	for cp, c := range w.Chunks {
		for i, id := range c {
			if id == 0 {
				continue // air is 0, and the array is already filled with zeros
			}
			x, y, z := cp.CX<<4+i&15-lo.X, cp.CY<<4+i>>8-lo.Y, cp.CZ<<4+i>>4&15-lo.Z
			bit := ((y*sz+z)*sx + x) * width
			value := uint64(remap[id])
			longs[bit/64] |= value << (bit % 64)
			if bit%64+width > 64 {
				longs[bit/64+1] |= value >> (64 - bit%64)
			}
		}
	}
	states := make(nbt.LongArray, 0, len(longs)*8)
	for _, v := range longs {
		states = binary.BigEndian.AppendUint64(states, v)
	}

	blockEntities := nbt.List{}
	for p, data := range w.BlockEntities {
		c, err := nbt.Decode(data)
		if err != nil {
			return nil, err
		}
		blockEntities = append(blockEntities, c.
			With("x", int32(p.X-lo.X)).With("y", int32(p.Y-lo.Y)).With("z", int32(p.Z-lo.Z)))
	}
	entities := nbt.List{}
	for _, e := range w.Entities {
		c, err := nbt.Decode(e.NBT)
		if err != nil {
			return nil, err
		}
		entities = append(entities, c.With("Pos", nbt.List{
			e.X - float64(lo.X), e.Y - float64(lo.Y), e.Z - float64(lo.Z),
		}))
	}

	src, name := info.Source, nbt.String(info.Name)
	region := compound(
		"Position", vec(lo.X, lo.Y, lo.Z),
		"Size", vec(sx, sy, sz),
		"BlockStatePalette", palette,
		"BlockStates", states,
		"TileEntities", blockEntities,
		"Entities", entities,
		"PendingBlockTicks", nbt.List{},
		"PendingFluidTicks", nbt.List{},
	)
	created := src.TimeCreated
	if created == 0 {
		created = info.Modified.UnixMilli()
	}
	root := compound(
		"MinecraftDataVersion", int32(src.DataVersion),
		"Version", int32(src.Version),
		"SubVersion", int32(src.SubVersion),
		"Metadata", compound(
			"Name", name,
			"Author", src.Author,
			"Description", src.Description,
			"RegionCount", int32(1),
			"TotalVolume", int32(volume),
			"TotalBlocks", int32(total),
			"TimeCreated", created,
			"TimeModified", info.Modified.UnixMilli(),
			"EnclosingSize", vec(sx, sy, sz),
		),
		"Regions", nbt.Compound{Fields: []nbt.Field{{Name: name, Value: region}}},
	)
	data, err := nbt.Encode(root)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	if _, err := gz.Write(data); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Size returns the size of the build and the number of its blocks, all zeros when it is empty.
func (w *World) Size() (width, height, length, blocks int) {
	lo, hi, total := w.bounds()
	if total == 0 {
		return 0, 0, 0, 0
	}
	return hi.X - lo.X + 1, hi.Y - lo.Y + 1, hi.Z - lo.Z + 1, total
}

// bounds returns the corners around all blocks, both inclusive, and the number of blocks.
func (w *World) bounds() (lo, hi Pos, total int) {
	for cp, c := range w.Chunks {
		for i, id := range c {
			if id == 0 {
				continue
			}
			p := Pos{cp.CX<<4 + i&15, cp.CY<<4 + i>>8, cp.CZ<<4 + i>>4&15}
			if total == 0 {
				lo, hi = p, p
			}
			total++
			lo = Pos{min(lo.X, p.X), min(lo.Y, p.Y), min(lo.Z, p.Z)}
			hi = Pos{max(hi.X, p.X), max(hi.Y, p.Y), max(hi.Z, p.Z)}
		}
	}
	return lo, hi, total
}

// usedPalette drops block states that are no longer on the map. Air stays first.
func (w *World) usedPalette() (palette nbt.List, remap []int, err error) {
	used := make([]bool, len(w.Palette))
	used[0] = true
	for _, c := range w.Chunks {
		for _, id := range c {
			if int(id) >= len(used) {
				return nil, nil, errors.New("block refers outside the palette")
			}
			used[id] = true
		}
	}
	remap = make([]int, len(w.Palette))
	for id, key := range w.Palette {
		if !used[id] {
			continue
		}
		remap[id] = len(palette)
		block, err := litematic.ParseBlock(key)
		if err != nil {
			return nil, nil, err
		}
		state := compound("Name", block.Name)
		if len(block.Props) > 0 {
			var props nbt.Compound
			for k, v := range block.Props {
				props.Fields = append(props.Fields, nbt.Field{Name: k, Value: v})
			}
			state = state.With("Properties", props)
		}
		palette = append(palette, state)
	}
	return palette, remap, nil
}

// compound takes name, value, name, value and so on.
func compound(pairs ...any) nbt.Compound {
	var c nbt.Compound
	for i := 0; i < len(pairs); i += 2 {
		c.Fields = append(c.Fields, nbt.Field{Name: pairs[i].(string), Value: pairs[i+1]})
	}
	return c
}

func vec(x, y, z int) nbt.Compound {
	return compound("x", int32(x), "y", int32(y), "z", int32(z))
}
