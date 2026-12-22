package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"

	"github.com/evyz/litematic-ai/services/api/internal/edit"
	"github.com/evyz/litematic-ai/services/api/internal/store"
)

// openMap loads the map from the path and answers with an error if the user has no access to it.
func (s *server) openMap(w http.ResponseWriter, r *http.Request, user store.User) (store.Map, bool) {
	m, err := s.store.Map(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return m, false
	}
	return m, true
}

func mapError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, store.ErrNotAuthor), errors.Is(err, store.ErrNotOwner), errors.Is(err, store.ErrNotPublisher):
		writeError(w, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, store.ErrTooLarge), errors.Is(err, store.ErrOutside), errors.Is(err, store.ErrExport),
		errors.Is(err, store.ErrBadRating):
		writeError(w, http.StatusUnprocessableEntity, "unprocessable", err.Error())
	case errors.Is(err, store.ErrFunds):
		writeError(w, http.StatusPaymentRequired, "insufficient_tokens", err.Error())
	case errors.Is(err, store.ErrChatBusy), errors.Is(err, store.ErrQueueFull), errors.Is(err, errNotReady),
		errors.Is(err, store.ErrHistoryChanged), errors.Is(err, store.ErrGroupMoved), errors.Is(err, store.ErrAlreadyMember),
		errors.Is(err, store.ErrPublished), errors.Is(err, store.ErrNotRated), errors.Is(err, store.ErrTooManyPacks):
		writeError(w, http.StatusConflict, "conflict", err.Error())
	default:
		internalError(w, err)
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, body any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "expected JSON")
		return false
	}
	return true
}

func (s *server) listBlocks(w http.ResponseWriter, r *http.Request, user store.User) {
	m, ok := s.openMap(w, r, user)
	if !ok {
		return
	}
	blocks, err := s.store.Blocks(r.Context(), m)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, blocks)
}

func (s *server) listEdits(w http.ResponseWriter, r *http.Request, user store.User) {
	m, ok := s.openMap(w, r, user)
	if !ok {
		return
	}
	edits, err := s.store.Edits(r.Context(), user.ID, m.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"current": m.EditNumber, "revision": m.Revision, "edits": edits})
}

func (s *server) createEdit(w http.ResponseWriter, r *http.Request, user store.User) {
	var request edit.Request
	if !readJSON(w, r, &request) {
		return
	}
	op, err := request.Compile()
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	id := r.PathValue("id")
	change, err := s.store.ApplyEdit(r.Context(), user.ID, id, request, op)
	s.finishChange(w, id, change, err)
}

func (s *server) goToEdit(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		Number   int
		Revision int64
	}
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	change, err := s.store.GoTo(r.Context(), user.ID, id, body.Number, body.Revision)
	s.finishChange(w, id, change, err)
}

func (s *server) finishChange(w http.ResponseWriter, mapID string, change store.Change, err error) {
	if err != nil {
		mapError(w, err)
		return
	}
	if change.Applied {
		s.hub.mapChanged(mapID, change.Chunks)
	}
	writeJSON(w, http.StatusOK, map[string]int{"current": change.Current, "changed": change.Changed})
}

func (s *server) listVersions(w http.ResponseWriter, r *http.Request, user store.User) {
	m, ok := s.openMap(w, r, user)
	if !ok {
		return
	}
	versions, err := s.store.Versions(r.Context(), m.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, versions)
}

func (s *server) createVersion(w http.ResponseWriter, r *http.Request, user store.User) {
	version, err := s.store.CreateVersion(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, version)
}

func (s *server) downloadVersion(w http.ResponseWriter, r *http.Request, user store.User) {
	m, ok := s.openMap(w, r, user)
	if !ok {
		return
	}
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		mapError(w, store.ErrNotFound)
		return
	}
	file, err := s.store.VersionFile(r.Context(), m.ID, number)
	if err != nil {
		mapError(w, err)
		return
	}
	writeFile(w, fmt.Sprintf("%s v%d.litematic", m.Name, number), file)
}

func writeFile(w http.ResponseWriter, name string, file []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Write(file)
}
