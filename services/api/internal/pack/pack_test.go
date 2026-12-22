package pack

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"image"
	"image/png"
	"strings"
	"testing"
)

func picture(t *testing.T, width, height int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func archive(t *testing.T, files map[string][]byte) *bytes.Reader {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(data)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b.Bytes())
}

func read(t *testing.T, files map[string][]byte) (*Pack, error) {
	t.Helper()
	r := archive(t, files)
	return Read(r, r.Size())
}

func TestPacks(t *testing.T) {
	x32 := picture(t, 32, 32)
	t.Run("a resource pack", func(t *testing.T) {
		p, err := read(t, map[string][]byte{
			"pack.mcmeta": []byte(`{"pack":{"pack_format":46,"description":"§6Golden §rpack"}}`),
			"pack.png":    picture(t, 64, 64),
			"assets/minecraft/textures/block/stone.png": x32,
			"assets/minecraft/textures/block/dirt.png":  x32,
			// Animated: a strip of frames.
			"assets/minecraft/textures/block/water_still.png": picture(t, 32, 32*4),
			"assets/minecraft/textures/block/torch.png":       picture(t, 16, 16),
			"assets/create/textures/block/gearbox.png":        x32,
			// Not needed: items, models, a texture in a subfolder, animation settings.
			"assets/minecraft/textures/item/apple.png":               x32,
			"assets/minecraft/models/block/stone.json":               []byte(`{}`),
			"assets/minecraft/textures/block/sub/thing.png":          x32,
			"assets/minecraft/textures/block/water_still.png.mcmeta": []byte(`{}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		if p.Description != "Golden pack" || p.Icon == nil || p.Resolution != 32 || len(p.Textures) != 5 {
			t.Fatalf("%q, icon %t, %dx, %d textures", p.Description, p.Icon != nil, p.Resolution, len(p.Textures))
		}
		for _, name := range []string{"minecraft:stone", "minecraft:water_still", "create:gearbox"} {
			if p.Textures[name] == nil {
				t.Errorf("no %s", name)
			}
		}
	})

	t.Run("the game, without pack.mcmeta", func(t *testing.T) {
		p, err := read(t, map[string][]byte{
			"net/minecraft/client/Main.class":           []byte("code"),
			"assets/minecraft/textures/block/stone.png": picture(t, 16, 16),
			"assets/minecraft/sounds.json":              []byte(`{}`),
		})
		if err != nil || p.Resolution != 16 || len(p.Textures) != 1 || p.Description != "" || p.Icon != nil {
			t.Fatalf("%+v, %v", p, err)
		}
	})

	t.Run("a pack zipped with its folder", func(t *testing.T) {
		p, err := read(t, map[string][]byte{
			"My Pack/pack.mcmeta":                               []byte(`{"pack":{"description":[{"text":"My "},{"text":"pack","extra":["!"]}]}}`),
			"My Pack/assets/minecraft/textures/block/stone.png": x32,
			// Another pack inside is ignored.
			"My Pack/old/pack.mcmeta":                              []byte(`{}`),
			"My Pack/old/assets/minecraft/textures/block/dirt.png": x32,
		})
		if err != nil || p.Description != "My pack!" || len(p.Textures) != 1 {
			t.Fatalf("%+v, %v", p, err)
		}
	})

	bad := map[string]struct {
		files map[string][]byte
		want  string
	}{
		"no textures": {map[string][]byte{"pack.mcmeta": []byte(`{}`)}, ErrNoTextures.Error()},
		"not a picture": {
			map[string][]byte{"assets/minecraft/textures/block/stone.png": []byte("text")}, "is not a PNG picture",
		},
		"too wide": {
			map[string][]byte{"assets/minecraft/textures/block/stone.png": picture(t, 1024, 1024)}, "1024 pixels wide",
		},
		"a huge file": {
			map[string][]byte{"assets/minecraft/textures/block/stone.png": make([]byte, MaxFileSize+1)}, ErrTooLarge.Error(),
		},
	}
	for name, tt := range bad {
		t.Run(name, func(t *testing.T) {
			if _, err := read(t, tt.files); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %v, want %q", err, tt.want)
			}
		})
	}
	if _, err := Read(bytes.NewReader([]byte("not a zip")), 9); err == nil {
		t.Error("read text as a zip")
	}

	// The archive says a texture is small, but it unpacks to more. Go stops at the size from the archive.
	var deflated bytes.Buffer
	fw, _ := flate.NewWriter(&deflated, flate.BestCompression)
	fw.Write(make([]byte, MaxFileSize*2))
	fw.Close()
	var bomb bytes.Buffer
	w := zip.NewWriter(&bomb)
	raw, err := w.CreateRaw(&zip.FileHeader{
		Name: "assets/minecraft/textures/block/stone.png", Method: zip.Deflate,
		CompressedSize64: uint64(deflated.Len()), UncompressedSize64: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw.Write(deflated.Bytes())
	w.Close()
	if _, err := Read(bytes.NewReader(bomb.Bytes()), int64(bomb.Len())); err == nil {
		t.Errorf("a zip bomb: %v", err)
	}
}
