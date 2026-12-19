package litematic

import (
	"encoding/binary"
	"testing"

	"github.com/evyz/litematic-ai/services/api/internal/nbt"
)

func TestUnpackWidths(t *testing.T) {
	for width := 2; width <= 12; width++ {
		const count = 300 // enough for every width to cross long boundaries
		longs := make([]uint64, (count*width+63)/64)
		want := make([]int, count)
		for i := range want {
			want[i] = (i*2654435761 + 7) & (1<<width - 1)
			for b := range width { // bit by bit, independent of unpack
				if want[i]>>b&1 == 1 {
					bit := i*width + b
					longs[bit/64] |= 1 << (bit % 64)
				}
			}
		}
		var packed nbt.LongArray
		for _, v := range longs {
			packed = binary.BigEndian.AppendUint64(packed, v)
		}
		for i := range want {
			if got := unpack(packed, width, i); got != want[i] {
				t.Fatalf("width %d, value %d: got %d, want %d", width, i, got, want[i])
			}
		}
	}
}

func TestAxis(t *testing.T) {
	tests := []struct {
		pos, size, lo, length int
		ok                    bool
	}{
		{0, 12, 0, 12, true},
		{10, -11, 0, 11, true},
		{-5, -3, -7, 3, true},
		{0, 0, 0, 0, false},
		{maxCoord, 5, maxCoord, 5, false},
	}
	for _, tt := range tests {
		lo, length, ok := axis(tt.pos, tt.size)
		if lo != tt.lo || length != tt.length || ok != tt.ok {
			t.Errorf("axis(%d, %d) = %d, %d, %v", tt.pos, tt.size, lo, length, ok)
		}
	}
}

func TestDecodeRejectsGarbage(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("hello"), {0x1f, 0x8b, 8, 0}} {
		if _, err := Decode(data); err == nil {
			t.Errorf("Decode(%v) succeeded", data)
		}
	}
}
