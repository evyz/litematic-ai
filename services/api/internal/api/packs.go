package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/files"
	"github.com/evyz/litematic-ai/services/api/internal/litematic"
	"github.com/evyz/litematic-ai/services/api/internal/pack"
	"github.com/evyz/litematic-ai/services/api/internal/store"
)

const (
	// The game itself is about 30 MB, most of it is code and sounds.
	maxPackUpload = 100 << 20
	maxPackName   = 80
	putWorkers    = 8
)

var textureFile = regexp.MustCompile(`^[a-z0-9_.-]+\.png$`)

// Option configures New.
type Option func(*server)

// WithFiles turns on texture packs. Without S3 their routes answer 503.
func WithFiles(b *files.Bucket) Option { return func(s *server) { s.files = b } }

func (s *server) packRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/packs", s.auth(s.uploadPack))
	mux.HandleFunc("GET /api/packs", s.auth(s.listPacks))
	mux.HandleFunc("GET /api/packs/{id}", s.auth(s.getPack))
	mux.HandleFunc("DELETE /api/packs/{id}", s.auth(s.deletePack))
	mux.HandleFunc("GET /api/community/packs", s.auth(s.listPublishedPacks))
	mux.HandleFunc("POST /api/packs/{id}/publish", s.auth(s.publishPack))
	mux.HandleFunc("DELETE /api/packs/{id}/publish", s.auth(s.unpublishPack))
	// Without a login: the browser loads them as pictures, and the id is a random UUID.
	mux.HandleFunc("GET /api/packs/{id}/icon", s.packIcon)
	mux.HandleFunc("GET /api/packs/{id}/textures/{namespace}/{file}", s.packTexture)
}

func packPrefix(id string) string { return "packs/" + id + "/" }

func (s *server) noFiles(w http.ResponseWriter) bool {
	if s.files == nil {
		writeError(w, http.StatusServiceUnavailable, "no_storage", "texture packs need S3 storage, see S3_ENDPOINT")
		return true
	}
	return false
}

// uploadPack accepts a multipart form: a .zip pack or the .jar of the game in "file" and an optional "name".
func (s *server) uploadPack(w http.ResponseWriter, r *http.Request, user store.User) {
	if s.noFiles(w) {
		return
	}
	if err := s.store.CanAddPack(r.Context(), user.ID); err != nil {
		mapError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPackUpload)
	// Larger parts go to a temporary file, the zip reader needs to jump around in it.
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "file is larger than 100 MB")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", "expected a multipart form with a file field")
		return
	}
	defer r.MultipartForm.RemoveAll()
	upload, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "expected a multipart form with a file field")
		return
	}
	defer upload.Close()
	p, err := pack.Read(upload, header.Size)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "bad_pack", err.Error())
		return
	}

	name := litematic.CleanText(r.FormValue("name"))
	if name == "" {
		name = litematic.CleanText(strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename)))
	}
	if name == "" {
		name = "Texture pack"
	}
	if utf8.RuneCountInString(name) > maxPackName {
		name = string([]rune(name)[:maxPackName])
	}
	row := store.TexturePack{
		ID: uuid.NewString(), UserID: user.ID, Name: name, Description: p.Description,
		Resolution: p.Resolution, HasIcon: p.Icon != nil,
	}
	for texture, data := range p.Textures {
		row.Textures = append(row.Textures, texture)
		row.Size += int64(len(data))
	}
	slices.Sort(row.Textures)

	if err := s.storePack(r.Context(), row.ID, p); err == nil {
		err = s.store.CreatePack(r.Context(), &row)
		if err != nil {
			s.removePack(row.ID)
			mapError(w, err)
			return
		}
	} else {
		s.removePack(row.ID)
		internalError(w, err)
		return
	}
	row.Count = len(row.Textures)
	row.Textures = nil
	writeJSON(w, http.StatusCreated, row)
}

// storePack puts the pictures to S3 several at a time: a pack has hundreds of small files.
func (s *server) storePack(ctx context.Context, id string, p *pack.Pack) error {
	type file struct {
		key  string
		data []byte
	}
	queue := make(chan file)
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	for range putWorkers {
		wg.Go(func() {
			for f := range queue {
				if err := s.files.Put(ctx, f.key, "image/png", f.data); err != nil {
					cancel(fmt.Errorf("store %s: %w", f.key, err))
				}
			}
		})
	}
	send := func(f file) bool {
		select {
		case queue <- f:
			return true
		case <-ctx.Done():
			return false
		}
	}
	ok := p.Icon == nil || send(file{packPrefix(id) + "pack.png", p.Icon})
	for name, data := range p.Textures {
		if !ok {
			break
		}
		namespace, texture, _ := strings.Cut(name, ":")
		ok = send(file{packPrefix(id) + "textures/" + namespace + "/" + texture + ".png", data})
	}
	close(queue)
	wg.Wait()
	return context.Cause(ctx)
}

// removePack deletes pictures even if the request was canceled.
func (s *server) removePack(id string) {
	if err := s.files.DeletePrefix(context.Background(), packPrefix(id)); err != nil {
		slog.Error("cannot remove a texture pack", "id", id, "err", err)
	}
}

func (s *server) listPacks(w http.ResponseWriter, r *http.Request, user store.User) {
	packs, err := s.store.Packs(r.Context(), user.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, packs)
}

// listPublishedPacks takes ?author= and ?before=, the cursor from the previous page.
func (s *server) listPublishedPacks(w http.ResponseWriter, r *http.Request, user store.User) {
	var before int64
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "Invalid cursor")
			return
		}
		before = n
	}
	list, next, err := s.store.PublishedPacks(r.Context(), user.ID, r.URL.Query().Get("author"), before)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"packs": list, "next": next})
}

// publishPack needs {"rights": true}: the author says they may share the pictures.
func (s *server) publishPack(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct{ Rights bool }
	if !readJSON(w, r, &body) {
		return
	}
	if !body.Rights {
		writeError(w, http.StatusUnprocessableEntity, "no_rights", "confirm that you may share these textures")
		return
	}
	p, err := s.store.PublishPack(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *server) unpublishPack(w http.ResponseWriter, r *http.Request, user store.User) {
	if err := s.store.UnpublishPack(r.Context(), user.ID, r.PathValue("id")); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) getPack(w http.ResponseWriter, r *http.Request, user store.User) {
	p, err := s.store.Pack(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *server) deletePack(w http.ResponseWriter, r *http.Request, user store.User) {
	if s.noFiles(w) {
		return
	}
	id := r.PathValue("id")
	if err := s.store.DeletePack(r.Context(), user.ID, id); err != nil {
		mapError(w, err)
		return
	}
	s.removePack(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) packIcon(w http.ResponseWriter, r *http.Request) {
	s.sendPicture(w, r, "pack.png")
}

func (s *server) packTexture(w http.ResponseWriter, r *http.Request) {
	namespace, file := r.PathValue("namespace"), r.PathValue("file")
	if !textureFile.MatchString(file) || !textureFile.MatchString(namespace+".png") {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	s.sendPicture(w, r, "textures/"+namespace+"/"+file)
}

// sendPicture streams a picture of a pack. A pack never changes, so the browser keeps it.
func (s *server) sendPicture(w http.ResponseWriter, r *http.Request, name string) {
	if s.noFiles(w) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	body, size, err := s.files.Get(r.Context(), packPrefix(id)+name)
	if errors.Is(err, files.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	defer body.Close()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	io.Copy(w, body)
}
