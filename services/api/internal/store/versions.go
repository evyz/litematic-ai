package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

// ErrExport wraps reasons that the user can understand, such as an empty project.
var ErrExport = errors.New("cannot export")

// Version describes a saved .litematic without its content.
type Version struct {
	Number    int       `json:"number"`
	Kind      string    `json:"kind"`
	Size      int       `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	// PublicationID is set while everyone can see this version.
	PublicationID *int64 `json:"publicationId,omitempty"`
}

// Versions returns saved files, newest first. Version 1 is the uploaded file.
func (s *Store) Versions(ctx context.Context, mapID string) ([]Version, error) {
	versions := []Version{}
	err := s.db.WithContext(ctx).Model(&MapVersion{}).
		Select(`number, kind, octet_length(file) as size, created_at, (select p.id from publications p
			where p.map_id = map_versions.map_id and p.version = number and p.unpublished_at is null) as publication_id`).
		Where("map_id = ?", mapID).Order("number desc").Scan(&versions).Error
	return versions, err
}

func (s *Store) VersionFile(ctx context.Context, mapID string, number int) ([]byte, error) {
	var v MapVersion
	err := s.db.WithContext(ctx).Where("map_id = ? and number = ?", mapID, number).Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return v.File, err
}

// CreateVersion exports the current state of the project to a new file.
func (s *Store) CreateVersion(ctx context.Context, userID int64, mapID string) (Version, error) {
	var version Version
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The lock keeps edits away while the blocks are being read.
		m, err := lockMap(tx, userID, mapID)
		if err != nil {
			return err
		}
		var source, last MapVersion
		if err := tx.Where("map_id = ? and number = 1", mapID).Take(&source).Error; err != nil {
			return err
		}
		if err := tx.Select("number").Where("map_id = ?", mapID).Order("number desc").Take(&last).Error; err != nil {
			return err
		}
		original, err := litematic.Decode(source.File)
		if err != nil {
			return err
		}
		w, err := loadWorld(tx, m)
		if err != nil {
			return err
		}
		now := time.Now()
		file, err := world.Export(w, world.ExportInfo{Name: m.Name, Source: original, Modified: now})
		if err != nil {
			return fmt.Errorf("%w: %w", ErrExport, err)
		}
		row := MapVersion{MapID: mapID, Number: last.Number + 1, Kind: "export", File: file, CreatedAt: now}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		version = Version{Number: row.Number, Kind: row.Kind, Size: len(file), CreatedAt: row.CreatedAt}
		return nil
	})
	return version, err
}

func loadWorld(tx *gorm.DB, m Map) (*world.World, error) {
	w := &world.World{
		Palette:       m.Palette,
		Chunks:        map[world.ChunkPos]*world.Chunk{},
		BlockEntities: map[world.Pos][]byte{},
	}
	var chunks []MapChunk
	if err := tx.Where("map_id = ?", m.ID).Find(&chunks).Error; err != nil {
		return nil, err
	}
	for _, c := range chunks {
		w.Chunks[world.ChunkPos{CX: c.CX, CY: c.CY, CZ: c.CZ}] = world.ParseChunk(c.Data)
	}
	var blockEntities []MapBlockEntity
	if err := tx.Where("map_id = ?", m.ID).Find(&blockEntities).Error; err != nil {
		return nil, err
	}
	for _, e := range blockEntities {
		w.BlockEntities[world.Pos{X: e.X, Y: e.Y, Z: e.Z}] = e.NBT
	}
	var entities []MapEntity
	if err := tx.Where("map_id = ?", m.ID).Order("id").Find(&entities).Error; err != nil {
		return nil, err
	}
	for _, e := range entities {
		w.Entities = append(w.Entities, world.Entity{X: e.X, Y: e.Y, Z: e.Z, NBT: e.NBT})
	}
	return w, nil
}
