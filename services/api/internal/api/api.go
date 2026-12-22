// Package api contains the HTTP handlers.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/evyz/litematic-ai/services/api/internal/cache"
	"github.com/evyz/litematic-ai/services/api/internal/files"
	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
	"github.com/evyz/litematic-ai/services/api/internal/store"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

const (
	maxUpload     = 32 << 20
	maxNameLength = 100
)

type server struct {
	store    *store.Store
	hub      *hub
	queue    *queue.Queue
	keycloak *keycloak.Client
	cache    *cache.Cache
	files    *files.Bucket
}

// New also starts checking sessions in the background until ctx is done.
func New(ctx context.Context, s *store.Store, q *queue.Queue, k *keycloak.Client, c *cache.Cache, opts ...Option) http.Handler {
	srv := &server{store: s, hub: newHub(c), queue: q, keycloak: k, cache: c}
	for _, opt := range opts {
		opt(srv)
	}
	go srv.watchSessions(ctx)
	go c.WatchPresence(ctx, srv.hub.peerChanged)
	q.OnChange = srv.hub.queueChanged
	mux := http.NewServeMux()
	s.OnWallet = srv.hub.walletChanged
	srv.walletRoutes(mux)
	srv.profileRoutes(mux)
	srv.memberRoutes(mux)
	srv.groupRoutes(mux)
	srv.publicationRoutes(mux)
	srv.packRoutes(mux)
	mux.HandleFunc("GET /healthz", srv.health)
	mux.HandleFunc("POST /api/auth/login", srv.login)
	mux.HandleFunc("POST /api/auth/register", srv.register)
	mux.HandleFunc("POST /api/auth/logout", srv.logout)
	mux.HandleFunc("POST /api/maps", srv.auth(srv.importMap))
	mux.HandleFunc("GET /api/maps", srv.auth(srv.listMaps))
	mux.HandleFunc("GET /api/maps/{id}", srv.auth(srv.getMap))
	mux.HandleFunc("GET /api/maps/{id}/blocks", srv.auth(srv.listBlocks))
	mux.HandleFunc("GET /api/maps/{id}/edits", srv.auth(srv.listEdits))
	mux.HandleFunc("POST /api/maps/{id}/edits", srv.auth(srv.createEdit))
	mux.HandleFunc("POST /api/maps/{id}/edits/goto", srv.auth(srv.goToEdit))
	mux.HandleFunc("GET /api/maps/{id}/versions", srv.auth(srv.listVersions))
	mux.HandleFunc("POST /api/maps/{id}/versions", srv.auth(srv.createVersion))
	mux.HandleFunc("GET /api/maps/{id}/versions/{number}/file", srv.auth(srv.downloadVersion))
	mux.HandleFunc("POST /api/maps/{id}/place", srv.auth(srv.placeGeneration))
	mux.HandleFunc("GET /api/maps/{id}/chats", srv.auth(srv.listChats))
	mux.HandleFunc("POST /api/maps/{id}/chats", srv.auth(srv.createChat))
	mux.HandleFunc("GET /api/chats/{id}", srv.auth(srv.getChat))
	mux.HandleFunc("DELETE /api/chats/{id}", srv.auth(srv.deleteChat))
	mux.HandleFunc("POST /api/chats/{id}/generations", srv.auth(srv.continueChat))
	mux.HandleFunc("GET /api/generations/{id}/blocks", srv.auth(srv.generationBlocks))
	mux.HandleFunc("POST /api/generations/{id}/cancel", srv.auth(srv.cancelGeneration))
	mux.HandleFunc("PUT /api/generations/{id}/rating", srv.auth(srv.rateGeneration))
	mux.HandleFunc("GET /api/queue", srv.auth(srv.getQueue))
	mux.HandleFunc("PUT /api/queue", srv.auth(srv.reorderQueue))
	mux.HandleFunc("GET /ws", srv.websocket)
	return mux
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		slog.Error("database is unavailable", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "error", "database": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "database": "ok"})
}

type mapSummary struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	DataVersion int       `json:"dataVersion"`
	CreatedAt   time.Time `json:"createdAt"`
	Owner       string    `json:"owner"`
	Mine        bool      `json:"mine"`
}

func summary(m store.Map, user store.User) mapSummary {
	return mapSummary{m.ID, m.Name, m.DataVersion, m.CreatedAt, m.Owner, m.UserID == user.ID}
}

func (s *server) listMaps(w http.ResponseWriter, r *http.Request, user store.User) {
	maps, err := s.store.Maps(r.Context(), user.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]mapSummary, len(maps))
	for i, m := range maps {
		out[i] = summary(m, user)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) getMap(w http.ResponseWriter, r *http.Request, user store.User) {
	m, ok := s.openMap(w, r, user)
	if !ok {
		return
	}
	columns, err := s.store.Columns(r.Context(), m.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	origin, err := s.store.MapOrigin(r.Context(), m)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		mapSummary
		Palette []string       `json:"palette"`
		Columns []store.Column `json:"columns"`
		// Only for a copy of a published build.
		Origin *store.Origin `json:"origin,omitempty"`
	}{summary(m, user), m.Palette, columns, origin})
}

// importMap accepts a multipart form: the .litematic in "file" and an optional project "name".
func (s *server) importMap(w http.ResponseWriter, r *http.Request, user store.User) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	upload, header, err := r.FormFile("file")
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "file is larger than 32 MB")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", "expected a multipart form with a file field")
		return
	}
	defer upload.Close()
	data, err := io.ReadAll(upload)
	if err != nil {
		internalError(w, err)
		return
	}

	file, err := litematic.Decode(data)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "bad_litematic", err.Error())
		return
	}
	built, err := world.Build(file)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "bad_litematic", err.Error())
		return
	}

	m := store.Map{UserID: user.ID, DataVersion: file.DataVersion, Palette: built.Palette}
	m.Name = litematic.CleanText(r.FormValue("name"))
	if utf8.RuneCountInString(m.Name) > maxNameLength {
		writeError(w, http.StatusBadRequest, "bad_request", "project name is too long")
		return
	}
	if m.Name == "" {
		m.Name = file.Name
	}
	// "Unnamed" is what Litematica writes by default.
	if m.Name == "" || m.Name == "Unnamed" {
		m.Name = litematic.CleanText(strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename)))
	}
	if err := s.store.CreateMap(r.Context(), &m, built, data); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":            m.ID,
		"name":          m.Name,
		"dataVersion":   m.DataVersion,
		"regions":       len(file.Regions),
		"palette":       len(built.Palette),
		"chunks":        len(built.Chunks),
		"blockEntities": len(built.BlockEntities),
		"entities":      len(built.Entities),
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func internalError(w http.ResponseWriter, err error) {
	slog.Error("internal error", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}
