package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// MaxPacks is how many texture packs one user may keep.
const MaxPacks = 20

var ErrTooManyPacks = errors.New("you already have 20 texture packs, delete one first")

// TexturePack is a resource pack of a user. Its pictures are in S3, see api/packs.go.
type TexturePack struct {
	ID          string    `json:"id"`
	UserID      int64     `json:"-"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Resolution  int       `json:"resolution"`
	Textures    []string  `json:"textures,omitempty" gorm:"serializer:json"`
	HasIcon     bool      `json:"hasIcon"`
	Size        int64     `json:"size"`
	CreatedAt   time.Time `json:"createdAt"`
	Count       int       `json:"count" gorm:"->"`
}

// CreatePack saves a pack whose pictures are already stored.
func (s *Store) CreatePack(ctx context.Context, p *TexturePack) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Uploads of one user wait for each other here, so the limit holds.
		if err := tx.Exec("select 1 from users where id = ? for update", p.UserID).Error; err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&TexturePack{}).Where("user_id = ?", p.UserID).Count(&n).Error; err != nil {
			return err
		}
		if n >= MaxPacks {
			return ErrTooManyPacks
		}
		p.CreatedAt = time.Now()
		return tx.Omit("Count").Create(p).Error
	})
}

// CanAddPack tells early, before the pictures are stored, that the user has no room for a pack.
func (s *Store) CanAddPack(ctx context.Context, userID int64) error {
	var n int64
	err := s.db.WithContext(ctx).Model(&TexturePack{}).Where("user_id = ?", userID).Count(&n).Error
	if err == nil && n >= MaxPacks {
		return ErrTooManyPacks
	}
	return err
}

// Packs lists the packs of a user, the newest first, without the names of textures.
func (s *Store) Packs(ctx context.Context, userID int64) ([]TexturePack, error) {
	packs := []TexturePack{}
	err := s.db.WithContext(ctx).Select("*, jsonb_array_length(textures) as count").Omit("textures").
		Where("user_id = ?", userID).Order("created_at desc").Find(&packs).Error
	for i := range packs {
		packs[i].Textures = nil
	}
	return packs, err
}

// Pack returns a pack with the names of its textures. For now only its owner sees it.
func (s *Store) Pack(ctx context.Context, userID int64, id string) (TexturePack, error) {
	var p TexturePack
	if _, err := uuid.Parse(id); err != nil {
		return p, ErrNotFound
	}
	err := s.db.WithContext(ctx).Select("*, jsonb_array_length(textures) as count").
		Where("id = ? and user_id = ?", id, userID).Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return p, ErrNotFound
	}
	return p, err
}

// DeletePack removes the row. The caller removes the pictures.
func (s *Store) DeletePack(ctx context.Context, userID int64, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return ErrNotFound
	}
	res := s.db.WithContext(ctx).Where("id = ? and user_id = ?", id, userID).Delete(&TexturePack{})
	if res.Error == nil && res.RowsAffected == 0 {
		return ErrNotFound
	}
	return res.Error
}
