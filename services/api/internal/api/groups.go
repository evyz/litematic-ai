package api

import (
	"net/http"
	"strconv"

	"github.com/evyz/litematic-ai/services/api/internal/store"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

func (s *server) groupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/maps/{id}/groups", s.auth(s.listGroups))
	mux.HandleFunc("GET /api/maps/{id}/groups/at", s.auth(s.groupAt))
	mux.HandleFunc("GET /api/maps/{id}/groups/{group}/blocks", s.auth(s.groupBlocks))
	mux.HandleFunc("POST /api/maps/{id}/groups/{group}/move", s.auth(s.moveGroup))
	mux.HandleFunc("POST /api/maps/{id}/groups/{group}/ungroup", s.auth(s.ungroup))
	mux.HandleFunc("POST /api/maps/{id}/groups/{group}/remove", s.auth(s.removeGroup))
}

func (s *server) listGroups(w http.ResponseWriter, r *http.Request, user store.User) {
	m, ok := s.openMap(w, r, user)
	if !ok {
		return
	}
	groups, err := s.store.Groups(r.Context(), m.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, groups)
}

// groupAt finds the build that was clicked.
func (s *server) groupAt(w http.ResponseWriter, r *http.Request, user store.User) {
	m, ok := s.openMap(w, r, user)
	if !ok {
		return
	}
	var at [3]int
	for i, name := range []string{"x", "y", "z"} {
		v, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 32)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "expected x, y and z")
			return
		}
		at[i] = int(v)
	}
	group, err := s.store.GroupAt(r.Context(), m.ID, world.Pos{X: at[0], Y: at[1], Z: at[2]})
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, group)
}

// groupBlocks has the same format as blocks of a generation.
func (s *server) groupBlocks(w http.ResponseWriter, r *http.Request, user store.User) {
	blueprint, err := s.store.GroupBlocks(r.Context(), user.ID, r.PathValue("id"), r.PathValue("group"))
	if err != nil {
		mapError(w, err)
		return
	}
	rotation, _ := strconv.Atoi(r.URL.Query().Get("rotation"))
	writeJSON(w, http.StatusOK, blueprint.Rotate(rotation).Preview())
}

// Placement in these requests comes from the group that the user has seen. If somebody else has moved
// it since then, the answer is 409.

func (s *server) moveGroup(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		Placement string
		At        [3]int
		Rotation  int
	}
	if !readJSON(w, r, &body) {
		return
	}
	at := world.Pos{X: body.At[0], Y: body.At[1], Z: body.At[2]}
	id := r.PathValue("id")
	change, err := s.store.MoveGroup(r.Context(), user.ID, id, r.PathValue("group"), body.Placement, at, body.Rotation)
	s.finishChange(w, id, change, err)
}

func (s *server) ungroup(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct{ Placement string }
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	change, err := s.store.Ungroup(r.Context(), user.ID, id, r.PathValue("group"), body.Placement)
	s.finishChange(w, id, change, err)
}

func (s *server) removeGroup(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct{ Placement string }
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	change, err := s.store.RemoveGroup(r.Context(), user.ID, id, r.PathValue("group"), body.Placement)
	s.finishChange(w, id, change, err)
}
