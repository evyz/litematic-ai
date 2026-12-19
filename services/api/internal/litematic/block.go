package litematic

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	blockName = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_./-]+$`)
	property  = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// Block is a block state: a name and its properties.
type Block struct {
	Name  string
	Props map[string]string
}

// ParseBlock reads a canonical key or what a user typed: "stone", "oak_log[axis=x]".
func ParseBlock(text string) (Block, error) {
	name, list, hasProps := strings.Cut(strings.TrimSpace(text), "[")
	if !strings.Contains(name, ":") {
		name = "minecraft:" + name
	}
	b := Block{Name: name, Props: map[string]string{}}
	if hasProps {
		list, closed := strings.CutSuffix(list, "]")
		if !closed {
			return b, fmt.Errorf("invalid block %q: missing ]", text)
		}
		for _, pair := range strings.Split(list, ",") {
			key, value, _ := strings.Cut(pair, "=")
			b.Props[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return b, b.validate()
}

func (b *Block) validate() error {
	if !blockName.MatchString(b.Name) {
		return fmt.Errorf("invalid block name %q", b.Name)
	}
	for key, value := range b.Props {
		if !property.MatchString(key) || !property.MatchString(value) {
			return fmt.Errorf("invalid property of block %s", b.Name)
		}
	}
	// These kinds of air make no difference for a build.
	if b.Name == "minecraft:cave_air" || b.Name == "minecraft:void_air" || b.Name == Air {
		*b = Block{Name: Air}
	}
	return nil
}

// Key is the canonical form: properties in brackets, sorted by name.
func (b Block) Key() string {
	if len(b.Props) == 0 {
		return b.Name
	}
	parts := make([]string, 0, len(b.Props))
	for key, value := range b.Props {
		parts = append(parts, key+"="+value)
	}
	slices.Sort(parts)
	return b.Name + "[" + strings.Join(parts, ",") + "]"
}
