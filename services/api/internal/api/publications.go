package api

import (
	"cmp"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/store"
	"github.com/evyz/litematic-ai/services/api/internal/world"
)

const (
	maxPreview           = 512 << 10
	maxDescriptionLength = 1000
)

func (s *server) publicationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/maps/{id}/versions/{number}/publish", s.auth(s.publish))
	mux.HandleFunc("GET /api/publications", s.auth(s.listPublications))
	mux.HandleFunc("GET /api/publications/{id}", s.auth(s.getPublication))
	mux.HandleFunc("GET /api/publications/{id}/preview", s.auth(s.publicationPreview))
	mux.HandleFunc("GET /api/publications/{id}/world", s.auth(s.publicationWorld))
	mux.HandleFunc("GET /api/publications/{id}/file", s.auth(s.downloadPublication))
	mux.HandleFunc("POST /api/publications/{id}/copy", s.auth(s.copyPublication))
	mux.HandleFunc("DELETE /api/publications/{id}", s.auth(s.unpublish))
}

type publicationView struct {
	store.Publication
	Mine bool `json:"mine"`
}

// publish accepts a multipart form: "title", "description" and an optional picture in "preview".
func (s *server) publish(w http.ResponseWriter, r *http.Request, user store.User) {
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		mapError(w, store.ErrNotFound)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPreview+64<<10)
	preview, ok := readPreview(w, r)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if !ok {
		return
	}
	p := store.Publication{
		UserID: user.ID, MapID: r.PathValue("id"), Version: number, Author: user.Name,
		Title:       litematic.CleanText(r.FormValue("title")),
		Description: litematic.CleanText(r.FormValue("description")),
	}
	if p.Title == "" || utf8.RuneCountInString(p.Title) > maxNameLength {
		writeError(w, http.StatusBadRequest, "bad_request", "title must have from 1 to 100 characters")
		return
	}
	if utf8.RuneCountInString(p.Description) > maxDescriptionLength {
		writeError(w, http.StatusBadRequest, "bad_request", "description is longer than 1000 characters")
		return
	}
	// VersionFile does not check access itself.
	if err := s.store.CheckOwner(r.Context(), user.ID, p.MapID); err != nil {
		mapError(w, err)
		return
	}
	file, err := s.store.VersionFile(r.Context(), p.MapID, number)
	if err != nil {
		mapError(w, err)
		return
	}
	_, built, err := openFile(file)
	if err != nil {
		internalError(w, err)
		return
	}
	p.Width, p.Height, p.Length, p.Blocks = built.Size()
	if p.Blocks == 0 {
		writeError(w, http.StatusUnprocessableEntity, "unprocessable", "this version has no blocks")
		return
	}
	if err := s.store.Publish(r.Context(), &p, file, preview); err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, publicationView{p, true})
}

// readPreview returns nil without an error when there is no picture.
func readPreview(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	upload, _, err := r.FormFile("preview")
	if errors.Is(err, http.ErrMissingFile) {
		return nil, true
	}
	var data []byte
	if err == nil {
		defer upload.Close()
		data, err = io.ReadAll(upload)
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge) || len(data) > maxPreview:
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the picture is larger than 512 KB")
	case err != nil:
		writeError(w, http.StatusBadRequest, "bad_request", "expected a multipart form")
	case !isPicture(http.DetectContentType(data)):
		writeError(w, http.StatusBadRequest, "bad_request", "the picture must be JPEG, PNG or WebP")
	default:
		return data, true
	}
	return nil, false
}

// isPicture lets in only formats that cannot carry scripts, unlike SVG.
func isPicture(contentType string) bool {
	return contentType == "image/jpeg" || contentType == "image/png" || contentType == "image/webp"
}

func openFile(data []byte) (*litematic.File, *world.World, error) {
	file, err := litematic.Decode(data)
	if err != nil {
		return nil, nil, err
	}
	built, err := world.Build(file)
	return file, built, err
}

// listPublications: ?before= is the id of the last one on the previous page, ?author= is a user name.
func (s *server) listPublications(w http.ResponseWriter, r *http.Request, user store.User) {
	var before int64
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		id, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "Invalid cursor")
			return
		}
		before = id
	}
	list, more, err := s.store.Publications(r.Context(), r.URL.Query().Get("author"), before)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]publicationView, len(list))
	for i, p := range list {
		out[i] = publicationView{p, p.UserID == user.ID}
	}
	writeJSON(w, http.StatusOK, map[string]any{"publications": out, "hasMore": more})
}

func (s *server) openPublication(w http.ResponseWriter, r *http.Request) (store.Publication, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		mapError(w, store.ErrNotFound)
		return store.Publication{}, false
	}
	p, err := s.store.Publication(r.Context(), id)
	if err != nil {
		mapError(w, err)
		return p, false
	}
	return p, true
}

func (s *server) getPublication(w http.ResponseWriter, r *http.Request, user store.User) {
	if p, ok := s.openPublication(w, r); ok {
		writeJSON(w, http.StatusOK, publicationView{p, p.UserID == user.ID})
	}
}

func (s *server) publicationPreview(w http.ResponseWriter, r *http.Request, _ store.User) {
	p, ok := s.openPublication(w, r)
	if !ok {
		return
	}
	data, err := s.store.PublicationPreview(r.Context(), p.ID)
	if err != nil {
		mapError(w, err)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// It never changes, but may be unpublished.
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(data)
}

// publicationWorld sends the whole build at once: u32 length of the JSON | JSON with the palette and
// columns | chunk frames, the same as in the WebSocket. Nothing there can be edited.
func (s *server) publicationWorld(w http.ResponseWriter, r *http.Request, _ store.User) {
	p, ok := s.openPublication(w, r)
	if !ok {
		return
	}
	data, err := s.store.PublicationFile(r.Context(), p.ID)
	if err != nil {
		mapError(w, err)
		return
	}
	_, built, err := openFile(data)
	if err != nil {
		internalError(w, err)
		return
	}
	positions, columns := layout(built)
	header, err := json.Marshal(map[string]any{"palette": built.Palette, "columns": columns})
	if err != nil {
		internalError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Vary", "Accept-Encoding")
	var out io.Writer = w
	// Sections are mostly air and repeated blocks: a big build becomes 35 times smaller.
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		packed := gzip.NewWriter(w)
		defer packed.Close()
		out = packed
	}
	if _, err := out.Write(append(binary.LittleEndian.AppendUint32(nil, uint32(len(header))), header...)); err != nil {
		return
	}
	for _, pos := range positions {
		frame := chunkFrame(store.MapChunk{CX: pos.CX, CY: pos.CY, CZ: pos.CZ, Data: built.Chunks[pos].Bytes()})
		if _, err := out.Write(frame); err != nil {
			slog.Debug("the client has left", "err", err)
			return
		}
	}
}

// layout returns the sections in a fixed order and the columns they are in.
func layout(w *world.World) ([]world.ChunkPos, []store.Column) {
	positions := make([]world.ChunkPos, 0, len(w.Chunks))
	for pos := range w.Chunks {
		positions = append(positions, pos)
	}
	slices.SortFunc(positions, func(a, b world.ChunkPos) int {
		return cmp.Or(cmp.Compare(a.CX, b.CX), cmp.Compare(a.CZ, b.CZ), cmp.Compare(a.CY, b.CY))
	})
	columns := []store.Column{}
	for _, pos := range positions {
		if last := len(columns) - 1; last >= 0 && columns[last].CX == pos.CX && columns[last].CZ == pos.CZ {
			columns[last].MaxCY = pos.CY
			continue
		}
		columns = append(columns, store.Column{CX: pos.CX, CZ: pos.CZ, MinCY: pos.CY, MaxCY: pos.CY})
	}
	return positions, columns
}

func (s *server) downloadPublication(w http.ResponseWriter, r *http.Request, _ store.User) {
	p, ok := s.openPublication(w, r)
	if !ok {
		return
	}
	file, err := s.store.PublicationFile(r.Context(), p.ID)
	if err != nil {
		mapError(w, err)
		return
	}
	writeFile(w, p.Title+".litematic", file)
}

func (s *server) copyPublication(w http.ResponseWriter, r *http.Request, user store.User) {
	p, ok := s.openPublication(w, r)
	if !ok {
		return
	}
	data, err := s.store.PublicationFile(r.Context(), p.ID)
	if err != nil {
		mapError(w, err)
		return
	}
	file, built, err := openFile(data)
	if err != nil {
		internalError(w, err)
		return
	}
	id, err := s.store.CopyPublication(r.Context(), user.ID, p, file.DataVersion, built, data)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (s *server) unpublish(w http.ResponseWriter, r *http.Request, user store.User) {
	p, ok := s.openPublication(w, r)
	if !ok {
		return
	}
	if err := s.store.Unpublish(r.Context(), user.ID, p.ID); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
