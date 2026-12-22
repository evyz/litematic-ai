package store

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Settings are chosen by the user for themself.
type Settings struct {
	// Others may see how many tokens the user has spent and on which days.
	ShowSpending bool `json:"showSpending"`
	// The chosen texture pack, nil for the bundled textures. It is changed by ChooseTexturePack.
	TexturePack *string `json:"texturePack" gorm:"column:texture_pack_id"`
}

// Profile is what any logged in user may see about another one. Balance and history are never here.
type Profile struct {
	Name         string `json:"name"`
	ShowSpending bool   `json:"showSpending"`
	// Only when the owner shows them.
	Spent *int64       `json:"spent,omitempty"`
	Days  []DailySpend `json:"days,omitempty"`
}

func (s *Store) Settings(ctx context.Context, userID int64) (Settings, error) {
	var settings Settings
	err := s.db.WithContext(ctx).Table("users").Select("show_spending, texture_pack_id").Where("id = ?", userID).Take(&settings).Error
	return settings, err
}

func (s *Store) SaveSettings(ctx context.Context, userID int64, settings Settings) error {
	return s.db.WithContext(ctx).Table("users").Where("id = ?", userID).Update("show_spending", settings.ShowSpending).Error
}

// ChooseTexturePack sets the pack the user sees the maps with, nil for the bundled textures.
// It is an own pack or a published one.
func (s *Store) ChooseTexturePack(ctx context.Context, userID int64, id *string) error {
	if id != nil {
		if _, err := uuid.Parse(*id); err != nil {
			return ErrNotFound
		}
	}
	res := s.db.WithContext(ctx).Exec(`update users set texture_pack_id = ? where id = ?
		and (?::uuid is null or exists (select 1 from texture_packs where id = ? and (user_id = ? or published_seq is not null)))`,
		id, userID, id, id, userID)
	if res.Error == nil && res.RowsAffected == 0 {
		return ErrNotFound
	}
	return res.Error
}

// PublicProfile finds a user by name. Keycloak keeps names unique, but a row of a deleted account may
// still have an old name: the newest account owns it.
func (s *Store) PublicProfile(ctx context.Context, name, zone string) (Profile, error) {
	db := s.db.WithContext(ctx)
	var user struct {
		ID           int64
		Name         string
		ShowSpending bool
	}
	err := db.Table("users").Select("id, name, show_spending").Where("name = ?", name).Order("id desc").Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Profile{}, ErrNotFound
	}
	if err != nil {
		return Profile{}, err
	}
	profile := Profile{Name: user.Name, ShowSpending: user.ShowSpending}
	if !user.ShowSpending {
		return profile, nil
	}
	var spent int64
	err = db.Raw(`select coalesce(-sum(tokens) filter(where kind='generation'), 0) from wallet_entries where user_id = ?`,
		user.ID).Scan(&spent).Error
	if err != nil {
		return Profile{}, err
	}
	profile.Spent = &spent
	profile.Days, err = s.DailySpending(ctx, user.ID, zone)
	return profile, err
}
