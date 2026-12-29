package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strconv"
	"time"

	"notes/internal/auth"
	"notes/internal/media"
	"notes/internal/store"
	"notes/internal/transfer"
)

func pathID(r *http.Request, name string) (string, error) {
	id := r.PathValue(name)
	if !auth.ValidID(id) {
		return "", errNotFound
	}
	return id, nil
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request, ses *session) error {
	since, err := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if err != nil || since < 0 {
		return errBad
	}
	c, err := s.st.Changes(r.Context(), ses.user.ID, since, 500)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, c)
}

func conflict(n *store.Note) error {
	return &apiError{status: http.StatusConflict, code: "conflict", body: map[string]any{"note": n}}
}

func (s *Server) putNote(w http.ResponseWriter, r *http.Request, ses *session) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Base int64
		Note store.Note
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		return err
	}
	if err := func() error {
		s.parsing <- struct{}{}
		defer func() { <-s.parsing }()
		if json.Unmarshal(body, &in) != nil {
			return errBad
		}
		in.Note.ID = id
		return in.Note.Normalize(auth.ValidID)
	}(); err != nil {
		return err
	}
	n, err := s.st.PutNote(r.Context(), ses.user.ID, in.Base, &in.Note)
	if errors.Is(err, store.ErrConflict) {
		return conflict(n)
	}
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, n)
}

func (s *Server) deleteNote(w http.ResponseWriter, r *http.Request, ses *session) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	base, err := strconv.ParseInt(r.URL.Query().Get("base"), 10, 64)
	if err != nil {
		return errBad
	}
	files, n, err := s.st.DeleteNote(r.Context(), ses.user.ID, id, base)
	if errors.Is(err, store.ErrConflict) {
		return conflict(n)
	}
	if err != nil {
		return err
	}
	s.files.RemoveAll(files)
	return reply(w, http.StatusOK, n)
}

func (s *Server) putLabel(w http.ResponseWriter, r *http.Request, ses *session) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Name string }
	if err := decode(w, r, small, &in); err != nil {
		return err
	}
	name, valid := store.CleanLabel(in.Name)
	if !valid {
		return errBad
	}
	l := &store.Label{ID: id, Name: name}
	if err := s.st.PutLabel(r.Context(), ses.user.ID, l); err != nil {
		return err
	}
	return reply(w, http.StatusOK, l)
}

func (s *Server) deleteLabel(w http.ResponseWriter, r *http.Request, ses *session) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	l := &store.Label{ID: id, Deleted: true}
	if err := s.st.PutLabel(r.Context(), ses.user.ID, l); err != nil {
		return err
	}
	return reply(w, http.StatusOK, l)
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request, ses *session) error {
	noteID, err := pathID(r, "id")
	if err != nil {
		return err
	}
	fid, err := pathID(r, "fid")
	if err != nil {
		return err
	}
	if r.ContentLength > s.cfg.MaxUpload {
		return errTooLarge
	}
	if r.ContentLength > 0 && ses.user.Usage+r.ContentLength > s.cfg.Quota {
		return store.ErrQuota
	}
	key := ses.user.ID + fid
	if _, busy := s.uploads.LoadOrStore(key, true); busy {
		return fail(http.StatusConflict, "busy")
	}
	defer s.uploads.Delete(key)

	f, err := s.st.File(r.Context(), ses.user.ID, fid)
	if err == nil { // a retry after a lost answer
		n, err := s.st.Note(r.Context(), ses.user.ID, f.NoteID)
		if err != nil {
			return err
		}
		return reply(w, http.StatusOK, n)
	}
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if n, err := s.st.Note(r.Context(), ses.user.ID, noteID); err != nil {
		return err
	} else if n.Deleted {
		return errNotFound
	}
	extend(w, time.Hour)
	rec := &store.File{UserID: ses.user.ID, ID: fid, NoteID: noteID, Name: r.URL.Query().Get("name")}
	body := http.MaxBytesReader(w, r.Body, s.cfg.MaxUpload)
	if err := s.files.Save(rec, body, r.Header.Get("Content-Type"), s.cfg.MaxUpload); err != nil {
		return err
	}
	n, err := s.st.AddFile(r.Context(), rec, s.cfg.Quota)
	if err != nil {
		s.files.Remove(ses.user.ID, fid)
		return err
	}
	return reply(w, http.StatusOK, n)
}

func (s *Server) getFile(w http.ResponseWriter, r *http.Request, ses *session) error {
	fid, err := pathID(r, "fid")
	if err != nil {
		return err
	}
	f, err := s.st.File(r.Context(), ses.user.ID, fid)
	if err != nil {
		return err
	}
	p, ctype, disposition := s.files.Path(ses.user.ID, fid), f.Mime, "inline"
	q := r.URL.Query()
	switch {
	case q.Has("thumb"):
		if !f.Thumb {
			return errNotFound
		}
		p, ctype = s.files.ThumbPath(ses.user.ID, fid), ""
	case !media.Inline(f.Mime):
		ctype, disposition = "application/octet-stream", "attachment"
	case q.Has("download"):
		disposition = "attachment"
	}
	in, err := os.Open(p)
	if err != nil {
		return err
	}
	defer in.Close()
	if ctype == "" { // our own thumbnail, a JPEG or PNG
		head := make([]byte, 16)
		n, _ := in.ReadAt(head, 0)
		ctype = http.DetectContentType(head[:n])
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.Name}))
	extend(w, time.Hour)
	http.ServeContent(w, r, "", time.UnixMilli(f.CreatedAt), in)
	return nil
}

func (s *Server) deleteFile(w http.ResponseWriter, r *http.Request, ses *session) error {
	fid, err := pathID(r, "fid")
	if err != nil {
		return err
	}
	n, err := s.st.DeleteFile(r.Context(), ses.user.ID, fid)
	if err != nil {
		return err
	}
	s.files.Remove(ses.user.ID, fid)
	return reply(w, http.StatusOK, n)
}

func (s *Server) export(w http.ResponseWriter, r *http.Request, ses *session) error {
	extend(w, 2*time.Hour)
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "notes-" + time.Now().Format("2006-01-02") + ".zip"}))
	if err := transfer.Export(r.Context(), s.st, s.files, ses.user.ID, w); err != nil {
		slog.Error("export failed", "error", err)
		panic(http.ErrAbortHandler) // a cut connection, so that nobody keeps half an export
	}
	return nil
}

func (s *Server) importZip(w http.ResponseWriter, r *http.Request, ses *session) error {
	select {
	case s.importing <- struct{}{}:
		defer func() { <-s.importing }()
	default:
		return fail(http.StatusConflict, "busy")
	}
	extend(w, 2*time.Hour)
	tmp, err := os.CreateTemp(s.files.Tmp, "import-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	size, err := io.Copy(tmp, http.MaxBytesReader(w, r.Body, s.cfg.MaxImport))
	if err != nil {
		return err
	}
	// From here on the import finishes even when the browser goes away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Hour)
	defer cancel()
	rep, err := transfer.Import(ctx, s.st, s.files, ses.user.ID, tmp, size,
		transfer.Limits{File: s.cfg.MaxUpload, Quota: s.cfg.Quota})
	switch {
	case errors.Is(err, transfer.ErrNotZip):
		return fail(http.StatusBadRequest, "not_zip")
	case errors.Is(err, transfer.ErrNoNotes):
		return fail(http.StatusBadRequest, "no_notes")
	case err != nil:
		return err
	}
	slog.Info("import finished", "user", ses.user.Username, "notes", rep.Notes, "files", rep.Files)
	return reply(w, http.StatusOK, rep)
}
