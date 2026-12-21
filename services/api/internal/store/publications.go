package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/evyz/litematic-ai/services/api/internal/world"
)

// PublicationPage is how many publications the feed returns at once.
const PublicationPage = 24

var (
	ErrPublished    = errors.New("this version is already published")
	ErrNotPublisher = errors.New("only the author of the publication can do this")
)

// Publication is a version of a project that everyone may see and copy, without its file.
type Publication struct {
	ID          int64     `json:"id"`
	UserID      int64     `json:"-"`
	MapID       string    `json:"-"`
	Version     int       `json:"-"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Length      int       `json:"length"`
	Blocks      int       `json:"blocks"`
	CreatedAt   time.Time `json:"createdAt"`
	Author      string    `json:"author" gorm:"->"`
	HasPreview  bool      `json:"hasPreview" gorm:"->"`
}

// Origin tells where a copied project comes from. The publication may be gone already.
type Origin struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Author    string `json:"author"`
	Published bool   `json:"published"`
}

// Publish shows a version of the user's own project to everyone. The file must be that of the version.
func (s *Store) Publish(ctx context.Context, p *Publication, file, preview []byte) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The project must not be deleted in the meantime.
		if _, err := findOwnMap(keepMap(tx), p.UserID, p.MapID); err != nil {
			return err
		}
		return tx.Raw(`insert into publications
			(user_id, map_id, version, title, description, width, height, length, blocks, file, preview)
			values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			on conflict (map_id, version) where unpublished_at is null do nothing returning id, created_at`,
			p.UserID, p.MapID, p.Version, p.Title, p.Description, p.Width, p.Height, p.Length, p.Blocks, file, preview,
		).Row().Scan(&p.ID, &p.CreatedAt)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPublished
	}
	p.HasPreview = preview != nil
	return err
}

func published(db *gorm.DB) *gorm.DB {
	return db.Table("publications p").Joins("join users u on u.id = p.user_id").Where("p.unpublished_at is null")
}

const publicationColumns = `p.id, p.user_id, p.map_id, p.version, p.title, p.description, p.width, p.height,
	p.length, p.blocks, p.created_at, u.name as author, p.preview is not null as has_preview`

// Publications returns the newest ones with an id less than before, if it is not 0, and whether there are more.
// An empty author means everyone.
func (s *Store) Publications(ctx context.Context, author string, before int64) ([]Publication, bool, error) {
	list := []Publication{}
	query := published(s.db.WithContext(ctx)).Select(publicationColumns).Order("p.id desc").Limit(PublicationPage + 1)
	if author != "" {
		query = query.Where("u.name = ?", author)
	}
	if before > 0 {
		query = query.Where("p.id < ?", before)
	}
	if err := query.Scan(&list).Error; err != nil {
		return nil, false, err
	}
	more := len(list) > PublicationPage
	return list[:min(len(list), PublicationPage)], more, nil
}

func (s *Store) Publication(ctx context.Context, id int64) (Publication, error) {
	var p Publication
	err := published(s.db.WithContext(ctx)).Select(publicationColumns).Where("p.id = ?", id).Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrNotFound
	}
	return p, err
}

// PublicationFile returns the .litematic of a publication.
func (s *Store) PublicationFile(ctx context.Context, id int64) ([]byte, error) {
	return s.publicationBytes(ctx, id, "file")
}

// PublicationPreview returns ErrNotFound when there is no picture.
func (s *Store) PublicationPreview(ctx context.Context, id int64) ([]byte, error) {
	return s.publicationBytes(ctx, id, "preview")
}

func (s *Store) publicationBytes(ctx context.Context, id int64, column string) ([]byte, error) {
	var rows [][]byte
	err := s.db.WithContext(ctx).Table("publications").Where("id = ? and unpublished_at is null", id).
		Pluck(column, &rows).Error
	if err == nil && (len(rows) == 0 || rows[0] == nil) {
		err = ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return rows[0], nil
}

// Unpublish hides a publication from everyone. Copies stay with their owners.
func (s *Store) Unpublish(ctx context.Context, userID, id int64) error {
	p, err := s.Publication(ctx, id)
	if err != nil {
		return err
	}
	if p.UserID != userID {
		return ErrNotPublisher
	}
	return s.db.WithContext(ctx).Exec(`update publications set unpublished_at = now(), file = null, preview = null
		where id = ? and unpublished_at is null`, id).Error
}

// CopyPublication makes a new project of the user from a publication.
func (s *Store) CopyPublication(ctx context.Context, userID int64, p Publication, dataVersion int, w *world.World, file []byte) (string, error) {
	m := Map{UserID: userID, Name: p.Title, DataVersion: dataVersion, Palette: w.Palette, CopiedFrom: &p.ID}
	err := s.CreateMap(ctx, &m, w, file)
	return m.ID, err
}

// MapOrigin returns nil when the project is not a copy.
func (s *Store) MapOrigin(ctx context.Context, m Map) (*Origin, error) {
	if m.CopiedFrom == nil {
		return nil, nil
	}
	var origin Origin
	err := s.db.WithContext(ctx).Raw(`select p.id, p.title, u.name as author, p.unpublished_at is null as published
		from publications p join users u on u.id = p.user_id where p.id = ?`, *m.CopiedFrom).Scan(&origin).Error
	return &origin, err
}
