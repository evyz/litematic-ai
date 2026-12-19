package nbt

import (
	"bytes"
	"testing"
)

func TestDecodeAndDocument(t *testing.T) {
	// {"c": {"n": byte 5}}
	data := []byte{10, 0, 0, 10, 0, 1, 'c', 1, 0, 1, 'n', 5, 0, 0}
	root, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := Get[Compound](root, "c")
	if !ok {
		t.Fatal("field c not found")
	}
	if n, ok := Get[int8](c, "n"); !ok || n != 5 {
		t.Fatalf("n = %d, %v", n, ok)
	}
	if want := []byte{10, 0, 0, 1, 0, 1, 'n', 5, 0}; !bytes.Equal(c.Document(), want) {
		t.Fatalf("Document() = %v", c.Document())
	}
}

func TestDecodeRejectsHostileInput(t *testing.T) {
	deep := []byte{10, 0, 0}
	for range 100_000 {
		deep = append(deep, 10, 0, 0)
	}
	// A list that claims 5 million empty compounds and really contains them.
	many := append([]byte{10, 0, 0, 9, 0, 0, 10, 0, 0x4c, 0x4b, 0x40}, make([]byte, 5_000_001)...)
	tests := map[string][]byte{
		"empty":         nil,
		"truncated":     {10, 0, 0, 3, 0, 1, 'a', 0},
		"huge array":    {10, 0, 0, 12, 0, 0, 0x7f, 0xff, 0xff, 0xff, 0},
		"negative size": {10, 0, 0, 7, 0, 0, 0xff, 0xff, 0xff, 0xff, 0},
		"huge list":     {10, 0, 0, 9, 0, 0, 1, 0x7f, 0xff, 0xff, 0xff, 0},
		"list of end":   {10, 0, 0, 9, 0, 0, 0, 0, 0, 0, 5, 0},
		"deep nesting":  deep,
		"too many tags": many,
	}
	for name, data := range tests {
		if _, err := Decode(data); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
