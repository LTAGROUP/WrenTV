package api

import (
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/backup"
)

func backupStatus(err error) int {
	switch {
	case errors.Is(err, backup.ErrNotFound):
		return 404
	case errors.Is(err, backup.ErrNoRoom):
		return 507
	}
	return 500
}

func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	b := s.ops().backups
	list, err := b.List()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	cfg := s.Cfg.Snapshot().Backup
	writeJSON(w, 200, map[string]any{"backups": list, "dir": b.Dir(), "enabled": cfg.Enabled, "keep": cfg.Keep,
		"restore": b.Status(), "canRestart": s.Console.Restart != nil})
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	info, err := s.ops().backups.Create(r.Context())
	if err != nil {
		writeErr(w, backupStatus(err), err.Error())
		return
	}
	writeJSON(w, 201, info)
}

// handleUploadBackup takes a zip as the body, or as the "file" part of a form.
func (s *Server) handleUploadBackup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, backup.MaxUpload+1<<20)
	var src io.Reader = r.Body
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind == "multipart/form-data" {
		parts, err := r.MultipartReader()
		if err != nil {
			writeErr(w, 400, "the upload can't be read")
			return
		}
		for {
			part, err := parts.NextPart()
			if err != nil {
				writeErr(w, 400, "choose a backup file")
				return
			}
			if part.FormName() == "file" {
				src = part
				break
			}
		}
	}
	info, err := s.ops().backups.Upload(r.Context(), src)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, info)
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	path, err := s.ops().backups.Path(name)
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	if err := s.ops().backups.Delete(chi.URLParam(r, "name")); err != nil {
		writeErr(w, backupStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeRestoreStaged(w http.ResponseWriter) {
	writeJSON(w, 200, map[string]any{"pending": true, "canRestart": s.Console.Restart != nil})
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	if err := s.ops().backups.Stage(r.Context(), chi.URLParam(r, "name")); err != nil {
		status := 400
		if errors.Is(err, backup.ErrNotFound) {
			status = 404
		}
		writeErr(w, status, err.Error())
		return
	}
	s.writeRestoreStaged(w)
}

func (s *Server) handleUndoRestore(w http.ResponseWriter, r *http.Request) {
	if err := s.ops().backups.Undo(r.Context()); err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	s.writeRestoreStaged(w)
}

func (s *Server) handleCancelRestore(w http.ResponseWriter, r *http.Request) {
	if err := s.ops().backups.Cancel(); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
