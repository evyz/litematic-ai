// Package store contains GORM models and database queries.
package store

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/evyz/litematic-ai/services/api/internal/world"
	"github.com/evyz/litematic-ai/services/api/migrations"
)

const sessionTTL = 30 * 24 * time.Hour

// ErrUnauthorized means a wrong password, or an unknown or expired token.
var ErrUnauthorized = errors.New("unauthorized")

var ErrNotFound = errors.New("not found")

type User struct {
	ID           int64
	Name         string
	PasswordHash string
}

type Session struct {
	TokenHash []byte `gorm:"primaryKey"`
	UserID    int64
	User      User
	ExpiresAt time.Time
}

type Map struct {
	ID          string `gorm:"default:gen_random_uuid()"`
	UserID      int64
	Name        string
	DataVersion int
	Palette     []string `gorm:"serializer:json"`
	EditNumber  int
	CreatedAt   time.Time
}

type MapChunk struct {
	MapID string `gorm:"primaryKey"`
	CX    int    `gorm:"column:cx;primaryKey;autoIncrement:false"`
	CY    int    `gorm:"column:cy;primaryKey;autoIncrement:false"`
	CZ    int    `gorm:"column:cz;primaryKey;autoIncrement:false"`
	Data  []byte
}

type MapBlockEntity struct {
	MapID string `gorm:"primaryKey"`
	X     int    `gorm:"primaryKey;autoIncrement:false"`
	Y     int    `gorm:"primaryKey;autoIncrement:false"`
	Z     int    `gorm:"primaryKey;autoIncrement:false"`
	NBT   []byte `gorm:"column:nbt"`
}

type MapEntity struct {
	ID      int64
	MapID   string
	X, Y, Z float64
	NBT     []byte `gorm:"column:nbt"`
}

type MapVersion struct {
	MapID     string `gorm:"primaryKey"`
	Number    int    `gorm:"primaryKey;autoIncrement:false"`
	Kind      string
	File      []byte
	CreatedAt time.Time
}

type Store struct {
	db       *gorm.DB
	OnWallet func(int64)
}

// Open connects to the database and applies migrations.
// The DSN is empty, so pgx reads the standard PGHOST, PGPORT, PGUSER, PGPASSWORD and PGDATABASE.
func Open(ctx context.Context) (*Store, error) {
	// The GORM logger is off because it prints whole queries, chunks included.
	// Errors are returned to the caller and logged there.
	db, err := gorm.Open(postgres.Open(""), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		return nil, err
	}
	if _, err := provider.Up(ctx); err != nil {
		return nil, fmt.Errorf("apply migrations: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Ping(ctx context.Context) error {
	db, err := s.db.DB()
	if err != nil {
		return err
	}
	return db.PingContext(ctx)
}

// Login checks the password and creates a session. The token itself is not stored.
func (s *Store) Login(ctx context.Context, name, password string) (string, error) {
	var user User
	err := s.db.WithContext(ctx).Where("name = ?", name).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrUnauthorized
	}
	if err != nil {
		return "", err
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return "", ErrUnauthorized
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	token := hex.EncodeToString(raw)
	session := Session{TokenHash: hashToken(token), UserID: user.ID, ExpiresAt: time.Now().Add(sessionTTL)}
	if err := s.db.WithContext(ctx).Omit("User").Create(&session).Error; err != nil {
		return "", err
	}
	return token, nil
}

func (s *Store) UserByToken(ctx context.Context, token string) (User, error) {
	var session Session
	err := s.db.WithContext(ctx).Joins("User").
		Where("token_hash = ? and expires_at > now()", hashToken(token)).Take(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return User{}, ErrUnauthorized
	}
	return session.User, err
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// CreateMap saves the whole project in one transaction. The uploaded file becomes version 1.
func (s *Store) CreateMap(ctx context.Context, m *Map, w *world.World, file []byte) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(m).Error; err != nil {
			return err
		}
		version := MapVersion{MapID: m.ID, Number: 1, Kind: "import", File: file}
		if err := tx.Create(&version).Error; err != nil {
			return err
		}

		// Chunks are encoded batch by batch to avoid a second copy of the map in memory.
		batch := make([]MapChunk, 0, 256)
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			err := tx.Create(&batch).Error
			batch = batch[:0]
			return err
		}
		for p, c := range w.Chunks {
			batch = append(batch, MapChunk{MapID: m.ID, CX: p.CX, CY: p.CY, CZ: p.CZ, Data: c.Bytes()})
			if len(batch) == cap(batch) {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		if err := flush(); err != nil {
			return err
		}

		blockEntities := make([]MapBlockEntity, 0, len(w.BlockEntities))
		for p, data := range w.BlockEntities {
			blockEntities = append(blockEntities, MapBlockEntity{MapID: m.ID, X: p.X, Y: p.Y, Z: p.Z, NBT: data})
		}
		if len(blockEntities) > 0 {
			if err := tx.CreateInBatches(blockEntities, 1000).Error; err != nil {
				return err
			}
		}
		entities := make([]MapEntity, 0, len(w.Entities))
		for _, e := range w.Entities {
			entities = append(entities, MapEntity{MapID: m.ID, X: e.X, Y: e.Y, Z: e.Z, NBT: e.NBT})
		}
		if len(entities) > 0 {
			return tx.CreateInBatches(entities, 1000).Error
		}
		return nil
	})
}

// Column is a non-empty chunk column with the range of its sections.
type Column struct {
	CX    int `json:"cx"`
	CZ    int `json:"cz"`
	MinCY int `json:"minCy" gorm:"column:min_cy"`
	MaxCY int `json:"maxCy" gorm:"column:max_cy"`
}

func (s *Store) Maps(ctx context.Context, userID int64) ([]Map, error) {
	var maps []Map
	err := s.db.WithContext(ctx).Omit("palette").Where("user_id = ?", userID).
		Order("created_at desc").Find(&maps).Error
	return maps, err
}

// Map returns ErrNotFound both for a missing map and for a map of another user.
func (s *Store) Map(ctx context.Context, userID int64, id string) (Map, error) {
	return findMap(s.db.WithContext(ctx), userID, id)
}

type BlockCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Blocks counts blocks by name, the most used first.
func (s *Store) Blocks(ctx context.Context, m Map) ([]BlockCount, error) {
	var chunks []MapChunk
	if err := s.db.WithContext(ctx).Select("data").Where("map_id = ?", m.ID).Find(&chunks).Error; err != nil {
		return nil, err
	}
	counts := make([]int, 1<<16)
	for _, chunk := range chunks {
		for _, id := range world.ParseChunk(chunk.Data) {
			counts[id]++
		}
	}
	byName := map[string]int{}
	for id, key := range m.Palette {
		if id == 0 || counts[id] == 0 {
			continue
		}
		name, _, _ := strings.Cut(key, "[")
		byName[name] += counts[id]
	}
	blocks := make([]BlockCount, 0, len(byName))
	for name, count := range byName {
		blocks = append(blocks, BlockCount{name, count})
	}
	slices.SortFunc(blocks, func(a, b BlockCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name))
	})
	return blocks, nil
}

func findMap(db *gorm.DB, userID int64, id string) (Map, error) {
	var m Map
	if _, err := uuid.Parse(id); err != nil {
		return m, ErrNotFound
	}
	err := db.Where("id = ? and user_id = ?", id, userID).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return m, ErrNotFound
	}
	return m, err
}

func (s *Store) Columns(ctx context.Context, mapID string) ([]Column, error) {
	columns := []Column{}
	err := s.db.WithContext(ctx).Model(&MapChunk{}).
		Select("cx, cz, min(cy) as min_cy, max(cy) as max_cy").
		Where("map_id = ?", mapID).Group("cx, cz").Order("cx, cz").Scan(&columns).Error
	return columns, err
}

// ColumnChunks returns all non-empty sections of one column.
func (s *Store) ColumnChunks(ctx context.Context, mapID string, cx, cz int) ([]MapChunk, error) {
	var chunks []MapChunk
	err := s.db.WithContext(ctx).Where("map_id = ? and cx = ? and cz = ?", mapID, cx, cz).
		Order("cy").Find(&chunks).Error
	return chunks, err
}
