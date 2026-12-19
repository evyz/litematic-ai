package nbt

import (
	"encoding/binary"
	"fmt"
	"math"
	"unicode/utf16"
)

// With returns a copy with one field replaced or added.
func (c Compound) With(name string, value any) Compound {
	out := Compound{Fields: make([]Field, 0, len(c.Fields)+1)}
	found := false
	for _, f := range c.Fields {
		if f.Name == name {
			f.Value, found = value, true
		}
		out.Fields = append(out.Fields, f)
	}
	if !found {
		out.Fields = append(out.Fields, Field{name, value})
	}
	return out
}

// String prepares a Go string for NBT, which stores characters outside of the basic plane,
// such as emoji, as surrogate pairs. Strings read from a file are already in this form.
func String(s string) string {
	var out []byte
	for _, r := range s {
		switch {
		case r == 0:
			out = append(out, 0xc0, 0x80)
		case r > 0xffff:
			hi, lo := utf16.EncodeRune(r)
			for _, v := range []rune{hi, lo} {
				out = append(out, 0xe0|byte(v>>12), 0x80|byte(v>>6)&0x3f, 0x80|byte(v)&0x3f)
			}
		default:
			out = append(out, string(r)...)
		}
	}
	return string(out)
}

// Encode writes a document with an empty root name. It accepts the same Go types as Decode returns.
func Encode(root Compound) ([]byte, error) {
	return appendValue([]byte{tagCompound, 0, 0}, root)
}

func typeOf(value any) (byte, error) {
	switch value.(type) {
	case int8:
		return tagByte, nil
	case int16:
		return tagShort, nil
	case int32:
		return tagInt, nil
	case int64:
		return tagLong, nil
	case float32:
		return tagFloat, nil
	case float64:
		return tagDouble, nil
	case ByteArray:
		return tagByteArray, nil
	case string:
		return tagString, nil
	case List:
		return tagList, nil
	case Compound:
		return tagCompound, nil
	case IntArray:
		return tagIntArray, nil
	case LongArray:
		return tagLongArray, nil
	}
	return 0, fmt.Errorf("nbt: cannot encode %T", value)
}

func appendString(out []byte, s string) ([]byte, error) {
	if len(s) > math.MaxUint16 {
		return nil, fmt.Errorf("nbt: string is too long")
	}
	return append(binary.BigEndian.AppendUint16(out, uint16(len(s))), s...), nil
}

func appendValue(out []byte, value any) ([]byte, error) {
	be := binary.BigEndian
	var err error
	switch v := value.(type) {
	case int8:
		return append(out, byte(v)), nil
	case int16:
		return be.AppendUint16(out, uint16(v)), nil
	case int32:
		return be.AppendUint32(out, uint32(v)), nil
	case int64:
		return be.AppendUint64(out, uint64(v)), nil
	case float32:
		return be.AppendUint32(out, math.Float32bits(v)), nil
	case float64:
		return be.AppendUint64(out, math.Float64bits(v)), nil
	case string:
		return appendString(out, v)
	case ByteArray:
		return append(be.AppendUint32(out, uint32(len(v))), v...), nil
	case IntArray:
		return append(be.AppendUint32(out, uint32(len(v)/4)), v...), nil
	case LongArray:
		return append(be.AppendUint32(out, uint32(len(v)/8)), v...), nil
	case List:
		typ := byte(tagEnd)
		if len(v) > 0 {
			if typ, err = typeOf(v[0]); err != nil {
				return nil, err
			}
		}
		out = be.AppendUint32(append(out, typ), uint32(len(v)))
		for _, item := range v {
			if t, err := typeOf(item); err != nil || t != typ {
				return nil, fmt.Errorf("nbt: list items have different types")
			}
			if out, err = appendValue(out, item); err != nil {
				return nil, err
			}
		}
		return out, nil
	case Compound:
		for _, f := range v.Fields {
			typ, err := typeOf(f.Value)
			if err != nil {
				return nil, err
			}
			if out, err = appendString(append(out, typ), f.Name); err != nil {
				return nil, err
			}
			if out, err = appendValue(out, f.Value); err != nil {
				return nil, err
			}
		}
		return append(out, tagEnd), nil
	}
	_, err = typeOf(value)
	return nil, err
}
