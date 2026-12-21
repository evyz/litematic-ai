package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const inviteTTL = 24 * time.Hour

var (
	ErrNotOwner      = errors.New("only the owner of the project can do this")
	ErrAlreadyMember = errors.New("this user is already in the project")
)

// Member is the owner or an editor of a project.
type Member struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Owner bool   `json:"owner"`
}

// SentInvite is what the owner sees, Invite is what the invited user sees.
type SentInvite struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type Invite struct {
	ID        string    `json:"id"`
	MapID     string    `json:"mapId"`
	MapName   string    `json:"mapName"`
	Owner     string    `json:"owner"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type MapInvite struct {
	ID        string `gorm:"default:gen_random_uuid()"`
	MapID     string
	UserID    int64
	ExpiresAt time.Time
}

type MapMember struct {
	MapID  string `gorm:"primaryKey"`
	UserID int64  `gorm:"primaryKey;autoIncrement:false"`
}

// Members returns the people of a project, the owner first. Invites are returned only to the owner.
func (s *Store) Members(ctx context.Context, userID int64, mapID string) ([]Member, []SentInvite, error) {
	db := s.db.WithContext(ctx)
	m, err := findMap(db, userID, mapID)
	if err != nil {
		return nil, nil, err
	}
	members, invites := []Member{}, []SentInvite{}
	err = db.Raw(`select u.id, u.name, u.id = ? as owner from map_access a join users u on u.id = a.user_id
		where a.map_id = ? order by owner desc, u.name`, m.UserID, mapID).Scan(&members).Error
	if err != nil || m.UserID != userID {
		return members, invites, err
	}
	err = db.Raw(`select i.id, u.name, i.expires_at from map_invites i join users u on u.id = i.user_id
		where i.map_id = ? and i.expires_at > now() order by u.name`, mapID).Scan(&invites).Error
	return members, invites, err
}

// CheckOwner is for actions that begin before the transaction.
func (s *Store) CheckOwner(ctx context.Context, userID int64, mapID string) error {
	_, err := findOwnMap(s.db.WithContext(ctx), userID, mapID)
	return err
}

func findOwnMap(db *gorm.DB, userID int64, mapID string) (Map, error) {
	m, err := findMap(db, userID, mapID)
	if err == nil && m.UserID != userID {
		err = ErrNotOwner
	}
	return m, err
}

// keepMap makes findMap wait for a deletion that is going on, and a deletion wait for this transaction.
// It does not stop edits.
func keepMap(tx *gorm.DB) *gorm.DB {
	return tx.Clauses(clause.Locking{Strength: "KEY SHARE"})
}

// everyoneOf returns the owner, the editors and those who are invited.
func everyoneOf(db *gorm.DB, mapID string) ([]int64, error) {
	var users []int64
	err := db.Raw(`select user_id from map_access where map_id = @map
		union select user_id from map_invites where map_id = @map`, map[string]any{"map": mapID}).Scan(&users).Error
	return users, err
}

// RenameMap returns everyone who sees the name.
func (s *Store) RenameMap(ctx context.Context, userID int64, mapID, name string) ([]int64, error) {
	var users []int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		m, err := findOwnMap(keepMap(tx), userID, mapID)
		if err != nil {
			return err
		}
		if err := tx.Model(&m).Update("name", name).Error; err != nil {
			return err
		}
		users, err = everyoneOf(tx, mapID)
		return err
	})
	return users, err
}

// DeletedMap tells who has lost a project and which of its AI requests are not finished.
type DeletedMap struct {
	Users []int64
	Jobs  []string
}

// DeleteMap removes a project for everyone. Why its row and chats stay is in 00009_delete_maps.sql.
func (s *Store) DeleteMap(ctx context.Context, userID int64, mapID string) (DeletedMap, error) {
	var deleted DeletedMap
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		m, err := findOwnMap(tx.Clauses(clause.Locking{Strength: "UPDATE"}), userID, mapID)
		if err != nil {
			return err
		}
		deleted.Users, err = everyoneOf(tx, mapID)
		if err != nil {
			return err
		}
		err = tx.Raw(`select g.id from generations g join chats c on c.id = g.chat_id
			where c.map_id = ? and g.status in ('queued', 'running')`, mapID).Scan(&deleted.Jobs).Error
		if err != nil {
			return err
		}
		for _, rows := range []any{
			&MapEdit{}, &MapChunk{}, &MapBlockEntity{}, &MapEntity{}, &MapVersion{}, &MapInvite{}, &MapMember{},
		} {
			if err := tx.Where("map_id = ?", mapID).Delete(rows).Error; err != nil {
				return err
			}
		}
		return tx.Model(&m).Update("deleted_at", time.Now()).Error
	})
	return deleted, err
}

// Invite invites an account of Keycloak and returns its user. They may have never logged in, so the
// user is created here if needed. A second invite only starts the 24 hours again.
func (s *Store) Invite(ctx context.Context, ownerID int64, mapID, keycloakID, name string) (int64, error) {
	var invited int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := findOwnMap(keepMap(tx), ownerID, mapID); err != nil {
			return err
		}
		user, err := saveUser(tx, keycloakID, name)
		if err != nil {
			return err
		}
		invited = user.ID
		var members int64
		if err := tx.Table("map_access").Where("map_id = ? and user_id = ?", mapID, user.ID).Count(&members).Error; err != nil {
			return err
		}
		if members > 0 {
			return ErrAlreadyMember
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "map_id"}, {Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"expires_at"}),
		}).Create(&MapInvite{MapID: mapID, UserID: user.ID, ExpiresAt: time.Now().Add(inviteTTL)}).Error
	})
	return invited, err
}

// Revoke takes back an invite and returns the user who had it.
func (s *Store) Revoke(ctx context.Context, ownerID int64, mapID, inviteID string) (int64, error) {
	db := s.db.WithContext(ctx)
	if _, err := findOwnMap(db, ownerID, mapID); err != nil {
		return 0, err
	}
	invite, err := takeInvite(db.Where("map_id = ?", mapID), inviteID)
	return invite.UserID, err
}

// Invites returns invites that wait for an answer of the user.
func (s *Store) Invites(ctx context.Context, userID int64) ([]Invite, error) {
	invites := []Invite{}
	err := s.db.WithContext(ctx).Raw(`
		select i.id, i.map_id, m.name as map_name, u.name as owner, i.expires_at
		from map_invites i join maps m on m.id = i.map_id join users u on u.id = m.user_id
		where i.user_id = ? and i.expires_at > now() order by i.expires_at desc`, userID).Scan(&invites).Error
	return invites, err
}

// Answer accepts or declines an invite and returns its project.
func (s *Store) Answer(ctx context.Context, userID int64, inviteID string, accept bool) (string, error) {
	var mapID string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		invite, err := takeInvite(tx.Where("user_id = ? and expires_at > now()", userID), inviteID)
		if err != nil {
			return err
		}
		mapID = invite.MapID
		if !accept {
			return nil
		}
		return tx.Create(&MapMember{MapID: mapID, UserID: userID}).Error
	})
	return mapID, err
}

// takeInvite deletes an invite, so it can be answered or revoked only once.
func takeInvite(db *gorm.DB, id string) (MapInvite, error) {
	var invites []MapInvite
	if _, err := uuid.Parse(id); err != nil {
		return MapInvite{}, ErrNotFound
	}
	if err := db.Clauses(clause.Returning{}).Where("id = ?", id).Delete(&invites).Error; err != nil {
		return MapInvite{}, err
	}
	if len(invites) == 0 {
		return MapInvite{}, ErrNotFound
	}
	return invites[0], nil
}

// RemoveMember is for the owner, or for an editor who leaves.
func (s *Store) RemoveMember(ctx context.Context, userID int64, mapID string, memberID int64) error {
	db := s.db.WithContext(ctx)
	m, err := findMap(db, userID, mapID)
	if err != nil {
		return err
	}
	if m.UserID != userID && memberID != userID {
		return ErrNotOwner
	}
	res := db.Where("map_id = ? and user_id = ?", mapID, memberID).Delete(&MapMember{})
	if res.Error == nil && res.RowsAffected == 0 {
		return ErrNotFound
	}
	return res.Error
}
