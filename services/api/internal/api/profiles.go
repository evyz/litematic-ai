package api

import (
	"net/http"
	"time"

	"github.com/evyz/litematic-ai/services/api/internal/store"
)

func (s *server) profileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", s.auth(func(w http.ResponseWriter, r *http.Request, u store.User) {
		settings, err := s.store.Settings(r.Context(), u.ID)
		if err != nil {
			internalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, settings)
	}))
	mux.HandleFunc("PUT /api/settings", s.auth(func(w http.ResponseWriter, r *http.Request, u store.User) {
		var settings store.Settings
		if !readJSON(w, r, &settings) {
			return
		}
		if err := s.store.SaveSettings(r.Context(), u.ID, settings); err != nil {
			internalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, settings)
	}))
	mux.HandleFunc("PUT /api/settings/texture-pack", s.auth(func(w http.ResponseWriter, r *http.Request, u store.User) {
		var body struct{ ID *string }
		if !readJSON(w, r, &body) {
			return
		}
		if err := s.store.ChooseTexturePack(r.Context(), u.ID, body.ID); err != nil {
			mapError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	// Any logged in user may open the profile of another one by name.
	mux.HandleFunc("GET /api/users/{name}", s.auth(func(w http.ResponseWriter, r *http.Request, _ store.User) {
		zone, ok := timeZone(w, r)
		if !ok {
			return
		}
		profile, err := s.store.PublicProfile(r.Context(), r.PathValue("name"), zone)
		if err != nil {
			mapError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, profile)
	}))
}

// timeZone reads ?zone=, the days of spending are counted in it. UTC when there is none.
func timeZone(w http.ResponseWriter, r *http.Request) (string, bool) {
	zone := r.URL.Query().Get("zone")
	if zone == "" {
		zone = "UTC"
	}
	if _, err := time.LoadLocation(zone); err != nil || zone == "Local" {
		writeError(w, http.StatusBadRequest, "invalid_zone", "Invalid time zone")
		return "", false
	}
	return zone, true
}
