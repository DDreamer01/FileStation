package server

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/filestation-v2/filestation/internal/fsutil"
	"github.com/filestation-v2/filestation/internal/store"
)

// Resumable upload protocol (tus-inspired, dead simple):
//   POST   /api/v1/uploads        { path, size, sha256? } -> 201 { id, offset, total_size }
//   HEAD   /api/v1/uploads/{id}   -> 200 Upload-Offset / Upload-Length headers
//   GET    /api/v1/uploads/{id}   -> 200 { id, offset, total_size, path }
//   PATCH  /api/v1/uploads/{id}   Header: Upload-Offset: <n>, body: chunk bytes -> 200/201
//   DELETE /api/v1/uploads/{id}   -> 204 abort and delete temp file

func (s *Server) handleUploadCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path   string `json:"path"`
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
	}
	if err := readJSON(r, &body, 16384); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	if body.Size < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid size"})
		return
	}
	if body.Size > s.cfg.MaxUpload {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "File exceeds max upload limit"})
		return
	}
	vpath, err := fsutil.CleanVirtualPath(body.Path)
	if err != nil || vpath == "/" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid target path"})
		return
	}
	p, ok := s.requireWrite(w, r, vpath)
	if !ok {
		return
	}
	abs, cleanV, err := fsutil.ResolveSafe(s.cfg.DataDir, vpath, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	di := fsutil.GetDiskInfo(s.cfg.DataDir)
	if di.Free > 0 && uint64(body.Size) > di.Free-64*(1<<20) {
		writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "Not enough free disk space"})
		return
	}

	// Zero-byte file can be committed atomically immediately.
	if body.Size == 0 {
		if _, err := fsutil.AtomicWriteStream(abs, strings.NewReader(""), s.cfg.MaxUpload); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.store.LogAudit(p.Actor, "upload", cleanV, s.clientIP(r))
		writeJSON(w, http.StatusCreated, map[string]any{"done": true, "path": cleanV, "offset": 0, "total_size": 0})
		return
	}

	id := fsutil.RandomHex(16)
	tmpPath := filepath.Join(s.uploadDir, id+".part")
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	_ = f.Close()

	u := &store.Upload{
		ID:         id,
		TargetPath: cleanV,
		TempPath:   tmpPath,
		TotalSize:  body.Size,
		Offset:     0,
		SHA256:     strings.ToLower(strings.TrimSpace(body.SHA256)),
		Overwrite:  true,
	}
	if err := s.store.CreateUpload(u); err != nil {
		_ = os.Remove(tmpPath)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Upload-Offset", "0")
	w.Header().Set("Upload-Length", strconv.FormatInt(body.Size, 10))
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         id,
		"path":       cleanV,
		"offset":     0,
		"total_size": body.Size,
		"done":       false,
	})
}

func (s *Server) handleUploadStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	u, err := s.store.GetUpload(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Upload not found"})
		return
	}
	if _, ok := s.requireWrite(w, r, u.TargetPath); !ok {
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(u.Offset, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(u.TotalSize, 10))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleUploadPatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	u, err := s.store.GetUpload(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Upload not found"})
		return
	}
	p, ok := s.requireWrite(w, r, u.TargetPath)
	if !ok {
		return
	}
	offsetStr := r.Header.Get("Upload-Offset")
	offset, err := strconv.ParseInt(offsetStr, 10, 64)
	if err != nil || offset < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing or invalid Upload-Offset header"})
		return
	}
	if offset != u.Offset {
		w.Header().Set("Upload-Offset", strconv.FormatInt(u.Offset, 10))
		writeJSON(w, http.StatusConflict, map[string]any{"error": "Offset mismatch", "offset": u.Offset})
		return
	}

	remaining := u.TotalSize - u.Offset
	f, err := os.OpenFile(u.TempPath, os.O_WRONLY, 0o600)
	if err != nil {
		writeJSON(w, http.StatusGone, map[string]string{"error": "Upload temp file missing"})
		return
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		_ = f.Close()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	n, err := io.Copy(f, io.LimitReader(r.Body, remaining+1))
	if err != nil {
		_ = f.Close()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if n > remaining {
		_ = f.Truncate(offset)
		_ = f.Close()
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Chunk exceeds declared upload size"})
		return
	}
	if err := f.Close(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	newOffset := offset + n
	s.bytesUpload.Add(n)
	if err := s.store.UpdateUploadOffset(id, newOffset); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(newOffset, 10))

	if newOffset < u.TotalSize {
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "offset": newOffset, "total_size": u.TotalSize, "done": false})
		return
	}

	// Upload complete: optional SHA-256 verification, then atomic move into DataDir.
	if u.SHA256 != "" {
		gotHash, err := fileSHA256(u.TempPath)
		if err != nil || gotHash != u.SHA256 {
			_ = os.Remove(u.TempPath)
			_ = s.store.DeleteUpload(id)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "SHA-256 checksum mismatch"})
			return
		}
	}

	dstAbs, cleanV, err := fsutil.ResolveSafe(s.cfg.DataDir, u.TargetPath, s.cfg.AllowDotfiles)
	if err != nil {
		_ = os.Remove(u.TempPath)
		_ = s.store.DeleteUpload(id)
		s.mapPathErr(w, err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	// Rename across filesystems falls back to atomic copy in destination dir.
	if err := os.Rename(u.TempPath, dstAbs); err != nil {
		in, openErr := os.Open(u.TempPath)
		if openErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": openErr.Error()})
			return
		}
		_, copyErr := fsutil.AtomicWriteStream(dstAbs, in, s.cfg.MaxUpload)
		_ = in.Close()
		_ = os.Remove(u.TempPath)
		if copyErr != nil {
			_ = s.store.DeleteUpload(id)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": copyErr.Error()})
			return
		}
	} else {
		_ = os.Chmod(dstAbs, 0o644)
	}
	_ = s.store.DeleteUpload(id)
	s.store.LogAudit(p.Actor, "upload", cleanV, s.clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "path": cleanV, "offset": newOffset, "total_size": u.TotalSize, "done": true})
}

func (s *Server) handleUploadAbort(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	u, err := s.store.GetUpload(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Upload not found"})
		return
	}
	if _, ok := s.requireWrite(w, r, u.TargetPath); !ok {
		return
	}
	_ = os.Remove(u.TempPath)
	_ = s.store.DeleteUpload(id)
	w.WriteHeader(http.StatusNoContent)
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
