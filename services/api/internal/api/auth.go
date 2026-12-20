package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/store"
)

// A ban in Keycloak takes effect within this time.
const sessionCheckEvery = 30 * time.Second

// Stricter than Keycloak, because names will be used in invites.
var validName = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,30}$`)

type credentials struct{ Name, Email, Password string }

func readCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	var body credentials
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "expected JSON with name and password")
		return body, false
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Email = strings.TrimSpace(body.Email)
	return body, true
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if body, ok := readCredentials(w, r); ok {
		s.startSession(w, r, body)
	}
}

func (s *server) register(w http.ResponseWriter, r *http.Request) {
	body, ok := readCredentials(w, r)
	if !ok {
		return
	}
	address, err := mail.ParseAddress(body.Email)
	problem := ""
	switch {
	case !validName.MatchString(body.Name):
		problem = "The name needs 3 to 30 Latin letters, digits, dots, dashes or underscores"
	case err != nil || address.Address != body.Email:
		problem = "Enter a valid e-mail"
	case utf8.RuneCountInString(body.Password) < 8:
		problem = "The password needs at least 8 characters"
	}
	if problem != "" {
		writeError(w, http.StatusBadRequest, "bad_request", problem)
		return
	}
	switch err := s.keycloak.Register(r.Context(), body.Name, body.Email, body.Password); {
	case errors.Is(err, keycloak.ErrTaken):
		writeError(w, http.StatusConflict, "taken", "This name or e-mail is already taken")
	case errors.Is(err, keycloak.ErrInvalid):
		writeError(w, http.StatusBadRequest, "bad_request", "This name, e-mail or password is not allowed")
	case err != nil:
		keycloakError(w, err)
	default:
		s.startSession(w, r, body)
	}
}

func (s *server) startSession(w http.ResponseWriter, r *http.Request, body credentials) {
	login, err := s.keycloak.Login(r.Context(), body.Name, body.Password)
	switch {
	case errors.Is(err, keycloak.ErrRejected):
		writeError(w, http.StatusUnauthorized, "unauthorized", "Wrong name or password")
		return
	case errors.Is(err, keycloak.ErrDisabled):
		writeError(w, http.StatusForbidden, "disabled", "This account is blocked")
		return
	case err != nil:
		keycloakError(w, err)
		return
	}
	token, err := s.store.CreateSession(r.Context(), login.UserID, login.Name, login.RefreshToken)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func keycloakError(w http.ResponseWriter, err error) {
	slog.Error("keycloak", "err", err)
	writeError(w, http.StatusServiceUnavailable, "unavailable", "Sign-in is not available now, try again in a minute")
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	session, ok := s.session(w, r)
	if !ok {
		return
	}
	if err := s.endSession(r.Context(), session); err != nil {
		internalError(w, err)
		return
	}
	if err := s.keycloak.Logout(r.Context(), session.RefreshToken); err != nil {
		slog.Error("keycloak logout", "err", err) // our session has ended anyway
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) endSession(ctx context.Context, session store.Session) error {
	if err := s.store.DeleteSession(ctx, session); err != nil {
		return err
	}
	s.hub.sessionEnded(session)
	return nil
}

// session requires a valid token: "Authorization: Bearer <token>".
func (s *server) session(w http.ResponseWriter, r *http.Request) (store.Session, bool) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	session, err := s.store.SessionByToken(r.Context(), token)
	if errors.Is(err, store.ErrUnauthorized) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "login required")
		return session, false
	}
	if err != nil {
		internalError(w, err)
		return session, false
	}
	return session, true
}

type userHandler func(http.ResponseWriter, *http.Request, store.User)

func (s *server) auth(next userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if session, ok := s.session(w, r); ok {
			next(w, r, session.User)
		}
	}
}

// watchSessions ends sessions that are not valid in Keycloak any more.
func (s *server) watchSessions(ctx context.Context) {
	ticker := time.NewTicker(sessionCheckEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := s.checkSessions(ctx); err != nil && ctx.Err() == nil {
			slog.Error("cannot check sessions", "err", err)
		}
	}
}

// checkSessions stops at the first failure: while Keycloak is down everyone stays logged in.
func (s *server) checkSessions(ctx context.Context) error {
	sessions, err := s.store.Sessions(ctx)
	if err != nil {
		return err
	}
	for _, session := range sessions {
		refreshToken, err := s.keycloak.Refresh(ctx, session.RefreshToken)
		if err == nil {
			err = s.store.SaveRefreshToken(ctx, session, refreshToken)
		} else if errors.Is(err, keycloak.ErrRejected) || errors.Is(err, keycloak.ErrDisabled) {
			err = s.rejectSession(ctx, session)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *server) rejectSession(ctx context.Context, session store.Session) error {
	active, err := s.keycloak.Active(ctx, session.User.KeycloakID)
	if err != nil {
		return err
	}
	// Before the session is deleted: if this fails, the next check tries again.
	if !active {
		if err := s.cancelJobs(ctx, session.UserID, ""); err != nil {
			return err
		}
	}
	slog.Info("session ended by Keycloak", "user", session.UserID, "active", active)
	return s.endSession(ctx, session)
}

// cancelJobs cancels requests of the user in one project, or in all of them if mapID is empty.
func (s *server) cancelJobs(ctx context.Context, userID int64, mapID string) error {
	jobs, err := s.store.Jobs(ctx, userID)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if mapID != "" && job.MapID != mapID {
			continue
		}
		wasRunning, err := s.store.Cancel(ctx, userID, job.ID)
		if err != nil {
			return err
		}
		if wasRunning {
			s.queue.StopWorker(job.ID)
		}
	}
	if len(jobs) > 0 {
		s.queue.Changed()
	}
	return nil
}
