package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/store"
)

// An invite tells whether a name exists, so the number of tries is limited.
const (
	inviteLimit  = 20
	inviteWindow = time.Minute
)

func (s *server) memberRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PATCH /api/maps/{id}", s.auth(s.renameMap))
	mux.HandleFunc("DELETE /api/maps/{id}", s.auth(s.deleteMap))
	mux.HandleFunc("GET /api/maps/{id}/members", s.auth(s.listMembers))
	mux.HandleFunc("DELETE /api/maps/{id}/members/{user}", s.auth(s.removeMember))
	mux.HandleFunc("POST /api/maps/{id}/invites", s.auth(s.createInvite))
	mux.HandleFunc("DELETE /api/maps/{id}/invites/{invite}", s.auth(s.revokeInvite))
	mux.HandleFunc("GET /api/invites", s.auth(s.listInvites))
	mux.HandleFunc("POST /api/invites/{id}/accept", s.auth(s.answerInvite(true)))
	mux.HandleFunc("POST /api/invites/{id}/decline", s.auth(s.answerInvite(false)))
}

func (s *server) listMembers(w http.ResponseWriter, r *http.Request, user store.User) {
	members, invites, err := s.store.Members(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members, "invites": invites, "me": user.ID})
}

func (s *server) createInvite(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct{ Name string }
	if !readJSON(w, r, &body) {
		return
	}
	mapID := r.PathValue("id")
	if err := s.store.CheckOwner(r.Context(), user.ID, mapID); err != nil {
		mapError(w, err)
		return
	}
	allowed, err := s.cache.Allow(r.Context(), "limit:invite:"+strconv.FormatInt(user.ID, 10), inviteLimit, inviteWindow)
	if err != nil {
		slog.Error("redis", "err", err) // invites are worth more than the limit
	} else if !allowed {
		writeError(w, http.StatusTooManyRequests, "too_many", "Too many invites, try again in a minute")
		return
	}
	// Names belong to Keycloak: it knows about renamed, blocked and deleted accounts.
	name := strings.ToLower(strings.TrimSpace(body.Name))
	account := keycloak.Account{}
	if validName.MatchString(name) {
		account, err = s.keycloak.Find(r.Context(), name)
	} else {
		err = keycloak.ErrNotFound
	}
	if errors.Is(err, keycloak.ErrNotFound) {
		writeError(w, http.StatusNotFound, "user_not_found", "User not found. Ask them to sign up and send you their nickname.")
		return
	}
	if err != nil {
		keycloakError(w, err)
		return
	}
	invited, err := s.store.Invite(r.Context(), user.ID, mapID, account.ID, account.Name)
	if err != nil {
		mapError(w, err)
		return
	}
	s.hub.accessChanged(mapID, invited)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) revokeInvite(w http.ResponseWriter, r *http.Request, user store.User) {
	mapID := r.PathValue("id")
	invited, err := s.store.Revoke(r.Context(), user.ID, mapID, r.PathValue("invite"))
	if err != nil {
		mapError(w, err)
		return
	}
	s.hub.accessChanged(mapID, invited)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) listInvites(w http.ResponseWriter, r *http.Request, user store.User) {
	invites, err := s.store.Invites(r.Context(), user.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, invites)
}

func (s *server) answerInvite(accept bool) userHandler {
	return func(w http.ResponseWriter, r *http.Request, user store.User) {
		mapID, err := s.store.Answer(r.Context(), user.ID, r.PathValue("id"), accept)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "This invite has expired or was taken back")
			return
		}
		if err != nil {
			mapError(w, err)
			return
		}
		s.hub.accessChanged(mapID, user.ID)
		writeJSON(w, http.StatusOK, map[string]string{"mapId": mapID})
	}
}

func (s *server) renameMap(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct{ Name string }
	if !readJSON(w, r, &body) {
		return
	}
	name := litematic.CleanText(body.Name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLength {
		writeError(w, http.StatusBadRequest, "bad_request", "name must have from 1 to 100 characters")
		return
	}
	mapID := r.PathValue("id")
	users, err := s.store.RenameMap(r.Context(), user.ID, mapID, name)
	if err != nil {
		mapError(w, err)
		return
	}
	for _, id := range users {
		s.hub.accessChanged(mapID, id)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) deleteMap(w http.ResponseWriter, r *http.Request, user store.User) {
	mapID := r.PathValue("id")
	deleted, err := s.store.DeleteMap(r.Context(), user.ID, mapID)
	if err != nil {
		mapError(w, err)
		return
	}
	s.hub.closeProject(mapID, 0, "This project was deleted")
	for _, id := range deleted.Users {
		s.hub.accessChanged(mapID, id)
	}
	// Nobody can see the results any more, so the reserved tokens go back, even if the owner has left.
	ctx := context.WithoutCancel(r.Context())
	for _, job := range deleted.Jobs {
		wasRunning, err := s.store.Cancel(ctx, 0, job)
		if err != nil {
			slog.Error("cancel a request of a deleted project", "id", job, "err", err)
			continue
		}
		if wasRunning {
			s.queue.StopWorker(job)
		}
	}
	if len(deleted.Jobs) > 0 {
		s.queue.Changed()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) removeMember(w http.ResponseWriter, r *http.Request, user store.User) {
	mapID := r.PathValue("id")
	member, err := strconv.ParseInt(r.PathValue("user"), 10, 64)
	if err != nil {
		mapError(w, store.ErrNotFound)
		return
	}
	if err := s.store.RemoveMember(r.Context(), user.ID, mapID, member); err != nil {
		mapError(w, err)
		return
	}
	s.hub.closeProject(mapID, member, "You no longer have access to this project")
	s.hub.accessChanged(mapID, member)
	if err := s.cancelJobs(r.Context(), member, mapID); err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
