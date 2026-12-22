package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/evyz/litematic-ai/services/api/internal/edit"
	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/plan"
	"github.com/evyz/litematic-ai/services/api/internal/store"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

const maxPrompt = 2000

func readPrompt(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body struct{ Prompt string }
	if !readJSON(w, r, &body) {
		return "", false
	}
	prompt := litematic.CleanText(body.Prompt)
	if prompt == "" || utf8.RuneCountInString(prompt) > maxPrompt {
		writeError(w, http.StatusBadRequest, "bad_request", "a request must have from 1 to 2000 characters")
		return "", false
	}
	return prompt, true
}

func (s *server) listChats(w http.ResponseWriter, r *http.Request, user store.User) {
	m, ok := s.openMap(w, r, user)
	if !ok {
		return
	}
	chats, err := s.store.Chats(r.Context(), user.ID, m.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, chats)
}

func (s *server) createChat(w http.ResponseWriter, r *http.Request, user store.User) {
	prompt, ok := readPrompt(w, r)
	if !ok {
		return
	}
	chat, err := s.store.StartChat(r.Context(), user.ID, r.PathValue("id"), prompt)
	if err != nil {
		mapError(w, err)
		return
	}
	chat.Author, chat.Mine = user.Name, true
	s.queue.Changed()
	writeJSON(w, http.StatusCreated, chat)
}

func (s *server) getChat(w http.ResponseWriter, r *http.Request, user store.User) {
	chat, generations, err := s.store.Chat(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		store.Chat
		Generations []store.Generation `json:"generations"`
	}{chat, generations})
}

func (s *server) deleteChat(w http.ResponseWriter, r *http.Request, user store.User) {
	active, err := s.store.DeleteChat(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	// The reserved tokens go back. A request that has just finished is already paid and stays so.
	ctx := context.WithoutCancel(r.Context())
	for _, id := range active {
		wasRunning, err := s.store.Cancel(ctx, user.ID, id)
		if err != nil {
			slog.Error("cancel a request of a deleted chat", "id", id, "err", err)
			continue
		}
		if wasRunning {
			s.queue.StopWorker(id)
		}
	}
	// Others see the list of chats change, as when a chat is started.
	s.queue.Changed()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) continueChat(w http.ResponseWriter, r *http.Request, user store.User) {
	prompt, ok := readPrompt(w, r)
	if !ok {
		return
	}
	if err := s.store.Continue(r.Context(), user.ID, r.PathValue("id"), prompt); err != nil {
		mapError(w, err)
		return
	}
	s.queue.Changed()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) getQueue(w http.ResponseWriter, r *http.Request, user store.User) {
	jobs, err := s.store.Jobs(r.Context(), user.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"online": s.queue.Online(), "jobs": jobs})
}

func (s *server) reorderQueue(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct{ IDs []string }
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.store.Reorder(r.Context(), user.ID, body.IDs); err != nil {
		internalError(w, err)
		return
	}
	s.queue.Changed()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) cancelGeneration(w http.ResponseWriter, r *http.Request, user store.User) {
	id := r.PathValue("id")
	wasRunning, err := s.store.Cancel(r.Context(), user.ID, id)
	if err != nil {
		mapError(w, err)
		return
	}
	if wasRunning {
		s.queue.StopWorker(id)
	}
	s.queue.Changed()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) rateGeneration(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct{ Rating int }
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.store.Rate(r.Context(), user.ID, r.PathValue("id"), body.Rating); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var errNotReady = errors.New("this generation has no result")

// blueprint builds a finished generation. Building is fast, so only the plan is stored.
func (s *server) blueprint(r *http.Request, user store.User, id string) (*plan.Blueprint, string, error) {
	g, err := s.store.Generation(r.Context(), user.ID, id)
	if err != nil {
		return nil, "", err
	}
	if g.Status != store.StatusDone {
		return nil, "", errNotReady
	}
	p, err := plan.Parse(g.Plan)
	if err != nil {
		return nil, "", err
	}
	blueprint, err := plan.Build(p)
	return blueprint, litematic.CleanText(p.Name), err
}

func (s *server) generationBlocks(w http.ResponseWriter, r *http.Request, user store.User) {
	blueprint, _, err := s.blueprint(r, user, r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	// Rotated here, so that the preview and the placed build cannot differ.
	rotation, _ := strconv.Atoi(r.URL.Query().Get("rotation"))
	writeJSON(w, http.StatusOK, blueprint.Rotate(rotation).Preview())
}

// placeGeneration writes a generated build to the map as an ordinary edit, so it can be undone.
func (s *server) placeGeneration(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		Generation string
		At         [3]int
		Rotation   int
	}
	if !readJSON(w, r, &body) {
		return
	}
	blueprint, name, err := s.blueprint(r, user, body.Generation)
	if err != nil {
		mapError(w, err)
		return
	}
	blueprint = blueprint.Rotate(body.Rotation)
	at := world.Pos{X: body.At[0], Y: body.At[1], Z: body.At[2]}
	request, op, err := edit.Place(name, at, blueprint.Size, blueprint.Blocks)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	id := r.PathValue("id")
	change, err := s.store.ApplyEdit(r.Context(), user.ID, id, request, op)
	s.finishChange(w, id, change, err)
}
