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

// PackPage is how many published packs the community shows at once.
const PackPage = 24

// TexturePack is a resource pack of a user. Its pictures are in S3, see api/packs.go.
// A published one is seen and may be chosen by everyone.
type TexturePack struct {
	ID          string    `json:"id"`
	UserID      int64     `json:"-"`
	Author      string    `json:"author" gorm:"->"`
	Mine        bool      `json:"mine" gorm:"->"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Resolution  int       `json:"resolution"`
	Textures    []string  `json:"textures,omitempty" gorm:"serializer:json"`
	HasIcon     bool      `json:"hasIcon"`
	Size        int64     `json:"size"`
	CreatedAt   time.Time `json:"createdAt"`
	Count       int       `json:"count" gorm:"->"`
	// Orders the community feed, nil while the pack is private.
	PublishedSeq *int64     `json:"-"`
	PublishedAt  *time.Time `json:"publishedAt"`
}

// packs selects packs with their author, whether the viewer owns them and how many textures they have.
func packs(db *gorm.DB, viewer int64) *gorm.DB {
	return db.Table("texture_packs p").Joins("join users u on u.id = p.user_id").
		Select("p.*, u.name as author, p.user_id = ? as mine, jsonb_array_length(p.textures) as count", viewer)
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
		return tx.Omit("Count", "Author", "Mine").Create(p).Error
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
	list := []TexturePack{}
	err := packs(s.db.WithContext(ctx), userID).Where("p.user_id = ?", userID).Order("p.created_at desc").Scan(&list).Error
	return withoutNames(list), err
}

// PublishedPacks lists the community packs of everyone or of one author, the newest first, and the cursor of
// the next page, 0 when there is none.
func (s *Store) PublishedPacks(ctx context.Context, viewer int64, author string, before int64) ([]TexturePack, int64, error) {
	list := []TexturePack{}
	query := packs(s.db.WithContext(ctx), viewer).Where("p.published_seq is not null").
		Order("p.published_seq desc").Limit(PackPage + 1)
	if author != "" {
		query = query.Where("u.name = ?", author)
	}
	if before > 0 {
		query = query.Where("p.published_seq < ?", before)
	}
	if err := query.Scan(&list).Error; err != nil {
		return nil, 0, err
	}
	var next int64
	if len(list) > PackPage {
		list = list[:PackPage]
		next = *list[PackPage-1].PublishedSeq
	}
	return withoutNames(list), next, nil
}

func withoutNames(list []TexturePack) []TexturePack {
	for i := range list {
		list[i].Textures = nil
	}
	return list
}

// Pack returns a pack with the names of its textures, if the viewer owns it or it is published.
func (s *Store) Pack(ctx context.Context, viewer int64, id string) (TexturePack, error) {
	var p TexturePack
	if _, err := uuid.Parse(id); err != nil {
		return p, ErrNotFound
	}
	err := packs(s.db.WithContext(ctx), viewer).
		Where("p.id = ? and (p.user_id = ? or p.published_seq is not null)", id, viewer).Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return p, ErrNotFound
	}
	return p, err
}

// PublishPack puts a pack of the user in the community. Publishing it again changes nothing.
func (s *Store) PublishPack(ctx context.Context, userID int64, id string) (TexturePack, error) {
	if _, err := uuid.Parse(id); err != nil {
		return TexturePack{}, ErrNotFound
	}
	res := s.db.WithContext(ctx).Exec(`update texture_packs
		set published_seq = coalesce(published_seq, nextval('texture_pack_publications')),
			published_at = coalesce(published_at, now())
		where id = ? and user_id = ?`, id, userID)
	if res.Error != nil {
		return TexturePack{}, res.Error
	}
	if res.RowsAffected == 0 {
		return TexturePack{}, ErrNotFound
	}
	p, err := s.Pack(ctx, userID, id)
	p.Textures = nil
	return p, err
}

// UnpublishPack takes a pack back from the community. Others who chose it get the built-in textures.
func (s *Store) UnpublishPack(ctx context.Context, userID int64, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return ErrNotFound
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(`update texture_packs set published_seq = null, published_at = null
			where id = ? and user_id = ?`, id, userID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return tx.Exec("update users set texture_pack_id = null where texture_pack_id = ? and id <> ?", id, userID).Error
	})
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
