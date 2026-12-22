// Package pack reads Minecraft resource packs (.zip) and the game itself (.jar): both keep textures in
// assets/<namespace>/textures/block/<name>.png. Only these textures and the picture of the pack are kept.
package pack

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png" // the decoder of DecodeConfig
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	MaxTextures = 8000
	MaxFileSize = 2 << 20 // one texture
	MaxSize     = 256 << 20
	MaxWidth    = 512
)

var (
	ErrNoTextures = errors.New("no block textures: a pack keeps them in assets/minecraft/textures/block/*.png")
	ErrTooLarge   = errors.New("the pack is too large")

	texturePath = regexp.MustCompile(`^assets/([a-z0-9_.-]+)/textures/block/([a-z0-9_.-]+)\.png$`)
	formatting  = regexp.MustCompile(`§.`)
)

type Pack struct {
	Description string
	// Icon is pack.png, nil if there is none.
	Icon []byte
	// Textures by full names, like minecraft:stone.
	Textures map[string][]byte
	// Resolution is the most common width of the textures: 16 for the game, 32 for a 32x pack.
	Resolution int
}

// Read takes a .zip or .jar. A pack may be zipped together with its folder, then pack.mcmeta shows where it starts.
func Read(r io.ReaderAt, size int64) (*Pack, error) {
	archive, err := zip.NewReader(r, size)
	if err != nil {
		return nil, errors.New("this is not a .zip or .jar file")
	}
	root := findRoot(archive.File)
	p := &Pack{Textures: map[string][]byte{}}
	widths := map[int]int{}
	var total uint64
	for _, f := range archive.File {
		name, ok := strings.CutPrefix(f.Name, root)
		if !ok || f.FileInfo().IsDir() {
			continue
		}
		match := texturePath.FindStringSubmatch(name)
		if match == nil && name != "pack.png" && name != "pack.mcmeta" {
			continue
		}
		// The sizes in the archive may lie, so reading is limited too.
		total += f.UncompressedSize64
		if f.UncompressedSize64 > MaxFileSize || total > MaxSize {
			return nil, fmt.Errorf("%w: %s", ErrTooLarge, f.Name)
		}
		data, err := readFile(f)
		if err != nil {
			return nil, err
		}
		switch {
		case name == "pack.mcmeta":
			p.Description = description(data)
		case name == "pack.png":
			if _, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
				p.Icon = data
			}
		default:
			config, _, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil {
				return nil, fmt.Errorf("%s is not a PNG picture", f.Name)
			}
			if config.Width == 0 || config.Width > MaxWidth {
				return nil, fmt.Errorf("%s is %d pixels wide, at most %d are supported", f.Name, config.Width, MaxWidth)
			}
			if len(p.Textures) == MaxTextures {
				return nil, fmt.Errorf("%w: more than %d textures", ErrTooLarge, MaxTextures)
			}
			p.Textures[match[1]+":"+match[2]] = data
			widths[config.Width]++
		}
	}
	if len(p.Textures) == 0 {
		return nil, ErrNoTextures
	}
	for width, n := range widths {
		if n > widths[p.Resolution] || n == widths[p.Resolution] && width < p.Resolution {
			p.Resolution = width
		}
	}
	return p, nil
}

// findRoot is the folder of the shallowest pack.mcmeta. The game has none, its textures are at the top.
func findRoot(files []*zip.File) string {
	var roots []string
	for _, f := range files {
		if path.Base(f.Name) == "pack.mcmeta" {
			roots = append(roots, strings.TrimSuffix(f.Name, "pack.mcmeta"))
		}
	}
	if len(roots) == 0 {
		return ""
	}
	return slices.MinFunc(roots, func(a, b string) int { return strings.Count(a, "/") - strings.Count(b, "/") })
}

func readFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, MaxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("%w: %s", ErrTooLarge, f.Name)
	}
	return data, nil
}

// description is the text of pack.description: a string, a text component or a list of them.
func description(data []byte) string {
	var meta struct {
		Pack struct {
			Description json.RawMessage `json:"description"`
		} `json:"pack"`
	}
	// Some packs start with a byte order mark.
	if json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &meta) != nil {
		return ""
	}
	text := strings.TrimSpace(formatting.ReplaceAllString(componentText(meta.Pack.Description), ""))
	if r := []rune(text); len(r) > 200 {
		text = string(r[:200])
	}
	return text
}

func componentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		var b strings.Builder
		for _, item := range list {
			b.WriteString(componentText(item))
		}
		return b.String()
	}
	var component struct {
		Text  string            `json:"text"`
		Extra []json.RawMessage `json:"extra"`
	}
	if json.Unmarshal(raw, &component) == nil {
		text := component.Text
		for _, item := range component.Extra {
			text += componentText(item)
		}
		return text
	}
	return ""
}
