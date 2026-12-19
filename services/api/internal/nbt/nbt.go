// Package nbt reads the NBT format from untrusted files.
package nbt

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	maxDepth = 64
	// An empty tag takes 1 byte in the file but dozens in memory,
	// so a small file could otherwise use gigabytes.
	maxTags = 2_000_000
)

const (
	tagEnd = iota
	tagByte
	tagShort
	tagInt
	tagLong
	tagFloat
	tagDouble
	tagByteArray
	tagString
	tagList
	tagCompound
	tagIntArray
	tagLongArray
)

var (
	errTruncated = errors.New("nbt: unexpected end of file")
	errTooDeep   = errors.New("nbt: nesting is too deep")
)

// Compound keeps fields in file order. raw is its unmodified payload.
type Compound struct {
	Fields []Field
	raw    []byte
}

type Field struct {
	Name  string
	Value any
}

type (
	List []any
	// Arrays are not unpacked: they are slices of the source bytes, big-endian.
	ByteArray []byte
	IntArray  []byte
	LongArray []byte
)

func (a LongArray) Len() int        { return len(a) / 8 }
func (a LongArray) At(i int) uint64 { return binary.BigEndian.Uint64(a[i*8:]) }

// Get returns a field of the given type. ok is false if it is missing or has another type.
func Get[T any](c Compound, name string) (value T, ok bool) {
	for _, f := range c.Fields {
		if f.Name == name {
			value, ok = f.Value.(T)
			return value, ok
		}
	}
	return value, false
}

// Document returns the compound as a standalone NBT document with an empty root name.
func (c Compound) Document() []byte {
	return append([]byte{tagCompound, 0, 0}, c.raw...)
}

// Decode parses uncompressed NBT. The result refers to data, which must not be modified.
func Decode(data []byte) (Compound, error) {
	r := &reader{data: data}
	typ, err := r.byte()
	if err != nil {
		return Compound{}, err
	}
	if typ != tagCompound {
		return Compound{}, errors.New("nbt: root must be a compound")
	}
	if _, err := r.string(); err != nil {
		return Compound{}, err
	}
	return r.compound(0)
}

type reader struct {
	data []byte
	pos  int
	tags int
}

func (r *reader) take(n int) ([]byte, error) {
	if n < 0 || n > len(r.data)-r.pos {
		return nil, errTruncated
	}
	b := r.data[r.pos : r.pos+n : r.pos+n]
	r.pos += n
	return b, nil
}

func (r *reader) byte() (byte, error) {
	b, err := r.take(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (r *reader) int32() (int32, error) {
	b, err := r.take(4)
	if err != nil {
		return 0, err
	}
	return int32(binary.BigEndian.Uint32(b)), nil
}

func (r *reader) string() (string, error) {
	b, err := r.take(2)
	if err != nil {
		return "", err
	}
	b, err = r.take(int(binary.BigEndian.Uint16(b)))
	return string(b), err
}

func (r *reader) array(elemSize int) ([]byte, error) {
	n, err := r.int32()
	if err != nil {
		return nil, err
	}
	if n < 0 || int64(n)*int64(elemSize) > int64(len(r.data)) {
		return nil, errTruncated
	}
	return r.take(int(n) * elemSize)
}

func (r *reader) compound(depth int) (Compound, error) {
	if depth > maxDepth {
		return Compound{}, errTooDeep
	}
	start := r.pos
	var c Compound
	for {
		typ, err := r.byte()
		if err != nil {
			return Compound{}, err
		}
		if typ == tagEnd {
			c.raw = r.data[start:r.pos:r.pos]
			return c, nil
		}
		name, err := r.string()
		if err != nil {
			return Compound{}, err
		}
		value, err := r.value(typ, depth)
		if err != nil {
			return Compound{}, err
		}
		c.Fields = append(c.Fields, Field{name, value})
	}
}

func (r *reader) list(depth int) (List, error) {
	if depth > maxDepth {
		return nil, errTooDeep
	}
	typ, err := r.byte()
	if err != nil {
		return nil, err
	}
	n, err := r.int32()
	if err != nil {
		return nil, err
	}
	// n comes from the file, so memory for n items is not allocated upfront.
	var list List
	for range n {
		value, err := r.value(typ, depth)
		if err != nil {
			return nil, err
		}
		list = append(list, value)
	}
	return list, nil
}

func (r *reader) value(typ byte, depth int) (any, error) {
	if r.tags++; r.tags > maxTags {
		return nil, errors.New("nbt: too many tags")
	}
	switch typ {
	case tagByte:
		b, err := r.byte()
		return int8(b), err
	case tagShort:
		b, err := r.take(2)
		if err != nil {
			return nil, err
		}
		return int16(binary.BigEndian.Uint16(b)), nil
	case tagInt:
		return r.int32()
	case tagLong:
		b, err := r.take(8)
		if err != nil {
			return nil, err
		}
		return int64(binary.BigEndian.Uint64(b)), nil
	case tagFloat:
		b, err := r.take(4)
		if err != nil {
			return nil, err
		}
		return math.Float32frombits(binary.BigEndian.Uint32(b)), nil
	case tagDouble:
		b, err := r.take(8)
		if err != nil {
			return nil, err
		}
		return math.Float64frombits(binary.BigEndian.Uint64(b)), nil
	case tagByteArray:
		b, err := r.array(1)
		return ByteArray(b), err
	case tagString:
		return r.string()
	case tagList:
		return r.list(depth + 1)
	case tagCompound:
		return r.compound(depth + 1)
	case tagIntArray:
		b, err := r.array(4)
		return IntArray(b), err
	case tagLongArray:
		b, err := r.array(8)
		return LongArray(b), err
	}
	return nil, fmt.Errorf("nbt: unknown tag type %d", typ)
}
