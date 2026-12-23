package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The same as the session limits in services/keycloak/realm.json.
const sessionTTL = 30 * 24 * time.Hour

// ErrUnauthorized means an unknown or expired token.
var ErrUnauthorized = errors.New("unauthorized")

type User struct {
	ID         int64
	KeycloakID string
	Name       string
}

type Session struct {
	TokenHash    []byte `gorm:"primaryKey"`
	UserID       int64
	User         User
	RefreshToken string
	ExpiresAt    time.Time
}

// CreateSession is called after Keycloak has checked the password. At the first login it also
// creates the user. The returned token itself is not stored.
func (s *Store) CreateSession(ctx context.Context, keycloakID, name, refreshToken string) (string, error) {
	raw := make([]byte, 32)
	rand.Read(raw)
	token := hex.EncodeToString(raw)
	var user User
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if user, err = saveUser(tx, keycloakID, name); err != nil {
			return err
		}
		return tx.Omit("User").Create(&Session{
			TokenHash: hashToken(token), UserID: user.ID, RefreshToken: refreshToken, ExpiresAt: time.Now().Add(sessionTTL),
		}).Error
	})
	if err != nil {
		return "", err
	}
	// At login, so accounts made before these gifts get them too.
	if err := s.GrantWelcome(ctx, user.ID, s.WelcomeTokens); err != nil {
		return "", err
	}
	if s.TestWorld {
		err = s.addTestWorld(ctx, user.ID)
	}
	return token, err
}

// saveUser creates the user of a Keycloak account, or updates the name: an admin may have changed it.
func saveUser(tx *gorm.DB, keycloakID, name string) (User, error) {
	user := User{KeycloakID: keycloakID, Name: name}
	return user, tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "keycloak_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"name"}),
	}).Create(&user).Error
}

func (s *Store) SessionByToken(ctx context.Context, token string) (Session, error) {
	var session Session
	err := s.db.WithContext(ctx).Joins("User").
		Where("token_hash = ? and expires_at > now()", hashToken(token)).Take(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Session{}, ErrUnauthorized
	}
	return session, err
}

// Sessions returns all active sessions and removes expired ones.
func (s *Store) Sessions(ctx context.Context) ([]Session, error) {
	db := s.db.WithContext(ctx)
	if err := db.Where("expires_at <= now()").Delete(&Session{}).Error; err != nil {
		return nil, err
	}
	var sessions []Session
	return sessions, db.Joins("User").Find(&sessions).Error
}

func (s *Store) SaveRefreshToken(ctx context.Context, session Session, refreshToken string) error {
	return s.db.WithContext(ctx).Model(&Session{}).Where("token_hash = ?", session.TokenHash).
		Update("refresh_token", refreshToken).Error
}

func (s *Store) DeleteSession(ctx context.Context, session Session) error {
	return s.db.WithContext(ctx).Where("token_hash = ?", session.TokenHash).Delete(&Session{}).Error
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
