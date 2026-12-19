package api

import (
	"bytes"
	"os"
	"testing"

	"github.com/evyz/litematic-ai/services/api/internal/store"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

const frameFixture = "../../../../contracts/chunk-frame.bin"

// The TypeScript client reads the same fixture. Run with UPDATE_FIXTURES=1 to rewrite it.
func TestChunkFrameFixture(t *testing.T) {
	var c world.Chunk
	for i := range c {
		c[i] = uint16(i * 7919)
	}
	got := chunkFrame(store.MapChunk{CX: -1, CY: 2, CZ: -300, Data: c.Bytes()})
	if len(got) != 8206 {
		t.Fatalf("frame is %d bytes, want 8206", len(got))
	}
	if os.Getenv("UPDATE_FIXTURES") != "" {
		if err := os.WriteFile(frameFixture, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(frameFixture)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("frame differs from the fixture")
	}
}

func TestColumnsAround(t *testing.T) {
	if got := columnsAround(5, -3, 0); len(got) != 1 || got[0] != (column{5, -3}) {
		t.Errorf("radius 0: %v", got)
	}
	got := columnsAround(0, 0, 4)
	if len(got) != 81 || got[0] != (column{0, 0}) {
		t.Errorf("radius 4: %d columns, first %v", len(got), got[0])
	}
}

func TestForgetKeepsOneExtraColumn(t *testing.T) {
	c := chunkStream{sent: map[column]bool{{0, 0}: true, {1, 0}: true, {2, 0}: true, {3, 0}: true}}
	c.forget(0, 0, 1)
	if len(c.sent) != 3 || c.sent[column{3, 0}] {
		t.Errorf("left %v", c.sent)
	}
}
