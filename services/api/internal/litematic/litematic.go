// Package litematic reads .litematic files: gzipped NBT with one or more regions.
package litematic

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"strings"

	"github.com/evyz/litematic-ai/services/api/internal/nbt"
)

const (
	maxUnpacked = 256 << 20
	maxVolume   = 64 << 20 // blocks in all regions together, e.g. 512x256x512
	maxCoord    = 30_000_000
	maxPalette  = 1 << 16

	Air = "minecraft:air"
)

type Vec3 struct{ X, Y, Z int }

type File struct {
	Name        string
	DataVersion int
	TotalBlocks int // non-air block count as stated in the metadata

	// Kept for the export. Strings are in the NBT form of UTF-8.
	Version, SubVersion int
	Author, Description string
	TimeCreated         int64

	Regions []Region
}

type Region struct {
	Name          string
	Pos           Vec3 // the corner where the selection started
	Min           Vec3 // the minimum corner, block indices start here
	Size          Vec3 // always positive
	Palette       []string
	BlockEntities []nbt.Compound
	Entities      []nbt.Compound

	states nbt.LongArray
	bits   int
}

// Index returns the block number inside the region. Coordinates are relative to Min.
func (r *Region) Index(x, y, z int) int {
	return (y*r.Size.Z+z)*r.Size.X + x
}

// State returns an index into the region palette.
func (r *Region) State(index int) int {
	return unpack(r.states, r.bits, index)
}

// unpack reads a tightly packed value, which may span two longs.
func unpack(longs nbt.LongArray, width, index int) int {
	bit := index * width
	i, offset := bit/64, bit%64
	v := longs.At(i) >> offset
	if offset+width > 64 {
		v |= longs.At(i+1) << (64 - offset)
	}
	return int(v & (1<<width - 1))
}

func Decode(file []byte) (*File, error) {
	gz, err := gzip.NewReader(bytes.NewReader(file))
	if err != nil {
		return nil, errors.New("not a .litematic file: gzip header is missing")
	}
	data, err := io.ReadAll(io.LimitReader(gz, maxUnpacked+1))
	if err != nil {
		return nil, fmt.Errorf("file is corrupted: %w", err)
	}
	if len(data) > maxUnpacked {
		return nil, errors.New("file is too large after decompression")
	}
	root, err := nbt.Decode(data)
	if err != nil {
		return nil, err
	}

	regions, ok := nbt.Get[nbt.Compound](root, "Regions")
	if !ok || len(regions.Fields) == 0 {
		return nil, errors.New("file has no regions")
	}
	version, ok := nbt.Get[int32](root, "MinecraftDataVersion")
	if !ok {
		return nil, errors.New("file has no MinecraftDataVersion")
	}
	meta, _ := nbt.Get[nbt.Compound](root, "Metadata")
	name, _ := nbt.Get[string](meta, "Name")
	total, _ := nbt.Get[int32](meta, "TotalBlocks")
	out := &File{Name: CleanText(name), DataVersion: int(version), TotalBlocks: int(total)}

	out.Version = 6 // every file has it, so this is only a guess for broken ones
	if v, ok := nbt.Get[int32](root, "Version"); ok {
		out.Version = int(v)
	}
	sub, _ := nbt.Get[int32](root, "SubVersion")
	out.SubVersion = int(sub)
	out.Author, _ = nbt.Get[string](meta, "Author")
	out.Description, _ = nbt.Get[string](meta, "Description")
	out.TimeCreated, _ = nbt.Get[int64](meta, "TimeCreated")

	volume := 0
	for _, f := range regions.Fields {
		c, ok := f.Value.(nbt.Compound)
		if !ok {
			return nil, fmt.Errorf("region %q is corrupted", f.Name)
		}
		region, err := decodeRegion(c, maxVolume-volume)
		if err != nil {
			return nil, fmt.Errorf("region %q: %w", f.Name, err)
		}
		region.Name = CleanText(f.Name)
		volume += region.Size.X * region.Size.Y * region.Size.Z
		out.Regions = append(out.Regions, *region)
	}
	return out, nil
}

func decodeRegion(c nbt.Compound, volumeLeft int) (*Region, error) {
	pos, ok1 := vec3(c, "Position")
	size, ok2 := vec3(c, "Size")
	if !ok1 || !ok2 {
		return nil, errors.New("Position or Size is missing")
	}
	r := &Region{Pos: pos}
	var okX, okY, okZ bool
	r.Min.X, r.Size.X, okX = axis(pos.X, size.X)
	r.Min.Y, r.Size.Y, okY = axis(pos.Y, size.Y)
	r.Min.Z, r.Size.Z, okZ = axis(pos.Z, size.Z)
	if !okX || !okY || !okZ {
		return nil, errors.New("invalid size or position")
	}
	// Divide instead of multiplying: a product of three sizes from the file may overflow.
	if r.Size.X > volumeLeft/r.Size.Y/r.Size.Z {
		return nil, errors.New("volume is too large")
	}
	volume := r.Size.X * r.Size.Y * r.Size.Z

	palette, _ := nbt.Get[nbt.List](c, "BlockStatePalette")
	if len(palette) == 0 || len(palette) > maxPalette {
		return nil, errors.New("invalid palette size")
	}
	for _, item := range palette {
		state, ok := item.(nbt.Compound)
		if !ok {
			return nil, errors.New("palette is corrupted")
		}
		key, err := blockKey(state)
		if err != nil {
			return nil, err
		}
		r.Palette = append(r.Palette, key)
	}

	r.bits = max(2, bits.Len(uint(len(palette)-1)))
	r.states, _ = nbt.Get[nbt.LongArray](c, "BlockStates")
	if r.states.Len() < (volume*r.bits+63)/64 {
		return nil, errors.New("BlockStates is shorter than the region size requires")
	}

	r.BlockEntities = compounds(c, "TileEntities")
	r.Entities = compounds(c, "Entities")
	return r, nil
}

// axis turns a signed size into the minimum corner and a positive length.
func axis(pos, size int) (lo, length int, ok bool) {
	lo, length = pos, size
	if size < 0 {
		lo, length = pos+size+1, -size
	}
	return lo, length, length > 0 && lo >= -maxCoord && lo+length <= maxCoord
}

func vec3(c nbt.Compound, name string) (Vec3, bool) {
	v, _ := nbt.Get[nbt.Compound](c, name)
	x, ok1 := nbt.Get[int32](v, "x")
	y, ok2 := nbt.Get[int32](v, "y")
	z, ok3 := nbt.Get[int32](v, "z")
	return Vec3{int(x), int(y), int(z)}, ok1 && ok2 && ok3
}

func compounds(c nbt.Compound, name string) []nbt.Compound {
	list, _ := nbt.Get[nbt.List](c, name)
	var out []nbt.Compound
	for _, item := range list {
		if v, ok := item.(nbt.Compound); ok {
			out = append(out, v)
		}
	}
	return out
}

func blockKey(state nbt.Compound) (string, error) {
	name, _ := nbt.Get[string](state, "Name")
	b := Block{Name: name, Props: map[string]string{}}
	properties, _ := nbt.Get[nbt.Compound](state, "Properties")
	for _, f := range properties.Fields {
		b.Props[f.Name], _ = f.Value.(string)
	}
	if err := b.validate(); err != nil {
		return "", err
	}
	return b.Key(), nil
}

// CleanText removes what Postgres does not accept in a text column.
func CleanText(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(s, "?"), "\x00", ""))
}
