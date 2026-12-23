package api

import (
	"context"
	"testing"
	"time"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/google/uuid"
)

func TestTestWorldPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, db := testStore(t, ctx)
	s.TestWorld = true
	account := uuid.NewString()
	login := func() int64 {
		t.Helper()
		token, err := s.CreateSession(ctx, account, "newcomer", "")
		must(err)
		session, err := s.SessionByToken(ctx, token)
		must(err)
		return session.User.ID
	}
	user := login()
	login()
	maps, err := s.Maps(ctx, user)
	must(err)
	if len(maps) != 1 || maps[0].Name != "Test world" {
		t.Fatalf("projects after two logins: %+v", maps)
	}

	var data []byte
	must(db.QueryRow("select file from map_versions where map_id = $1 and number = 1", maps[0].ID).Scan(&data))
	file, err := litematic.Decode(data)
	must(err)
	size := file.Regions[0].Size
	if size.X != 50 || size.Y != 1 || size.Z != 50 || file.TotalBlocks != 2500 {
		t.Fatalf("size %+v, %d blocks", size, file.TotalBlocks)
	}
	var chunks int
	must(db.QueryRow("select count(*) from map_chunks where map_id = $1", maps[0].ID).Scan(&chunks))
	if chunks != 16 {
		t.Fatalf("%d chunks", chunks)
	}

	_, err = db.Exec("update maps set deleted_at = now() where id = $1", maps[0].ID)
	must(err)
	login()
	if maps, err = s.Maps(ctx, user); err != nil || len(maps) != 0 {
		t.Fatalf("a deleted test world came back: %+v, %v", maps, err)
	}
}
