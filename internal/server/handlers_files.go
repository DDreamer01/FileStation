package server

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/filestation-v2/filestation/internal/fsutil"
	"github.com/filestation-v2/filestation/internal/thumbs"
)

func (s *Server) handleFileGet(w http.ResponseWriter, r *http.Request) {
	rest := r.PathValue("rest")
	vpath, err := fsutil.CleanVirtualPath(rest)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	if _, ok := s.requireRead(w, r, vpath); !ok {
		return
	}
	abs, _, err := fsutil.ResolveSafe(s.cfg.DataDir, vpath, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	info, err := os.Stat(abs)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	if info.IsDir() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Path is a directory; use /api/v1/list?path=..."})
		return
	}

	if thumbSize := r.URL.Query().Get("thumb"); thumbSize != "" {
		maxDim := 320
		if thumbSize == "md" || thumbSize == "640" {
			maxDim = 640
		}
		outPath, err := s.thumbs.Get(r.Context(), abs, maxDim)
		if err != nil {
			if errors.Is(err, thumbs.ErrUnsupported) || errors.Is(err, thumbs.ErrNoFFmpeg) {
				http.Error(w, "Thumbnail unavailable", http.StatusNotFound)
				return
			}
			http.Error(w, "Thumbnail failed", http.StatusNotFound)
			return
		}
		f, err := os.Open(outPath)
		if err != nil {
			http.Error(w, "Thumbnail missing", http.StatusNotFound)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			http.Error(w, "Thumbnail missing", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=604800")
		s.bytesServed.Add(st.Size())
		http.ServeContent(w, r, "thumb.jpg", st.ModTime(), f)
		return
	}

	isPreview := r.URL.Query().Get("preview") == "1"
	s.serveFileSafe(w, r, abs, info, isPreview)
}

func (s *Server) serveFileSafe(w http.ResponseWriter, r *http.Request, abs string, info os.FileInfo, isPreview bool) {
	name := info.Name()
	ctype := fsutil.MimeType(name)
	active := fsutil.IsActiveContent(name)

	// Optional Nginx X-Accel-Redirect offload.
	if s.cfg.AccelPrefix != "" && !active {
		if rel, err := filepath.Rel(s.cfg.DataDir, abs); err == nil {
			accelURI := strings.TrimRight(s.cfg.AccelPrefix, "/") + "/" + filepath.ToSlash(rel)
			w.Header().Set("Content-Type", ctype)
			w.Header().Set("ETag", fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size()))
			w.Header().Set("Cache-Control", "private, max-age=3600")
			if !isPreview {
				w.Header().Set("Content-Disposition", contentDispositionAttachment(name))
			}
			w.Header().Set("X-Accel-Redirect", accelURI)
			w.WriteHeader(http.StatusOK)
			return
		}
	}

	f, err := os.Open(abs)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", ctype)
	w.Header().Set("ETag", fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size()))
	w.Header().Set("Cache-Control", "private, max-age=3600")

	// Never let uploaded HTML/SVG/XML execute scripts in the FileStation origin!
	if active {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'")
		if !isPreview {
			w.Header().Set("Content-Disposition", contentDispositionAttachment(name))
		}
	} else if !isPreview {
		w.Header().Set("Content-Disposition", contentDispositionAttachment(name))
	}

	cw := &countingResponseWriter{ResponseWriter: w, counter: &s.bytesServed}
	http.ServeContent(cw, r, name, info.ModTime(), f)
}

func (s *Server) handleFilePut(w http.ResponseWriter, r *http.Request) {
	rest := r.PathValue("rest")
	rawPath := "/" + rest
	if strings.HasSuffix(r.URL.Path, "/") {
		// Support `curl -T file.mp4 https://host/files/folder/` using Content-Disposition or filename fallback.
		fname := extractFilenameFromCD(r.Header.Get("Content-Disposition"))
		if fname == "" {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": "Target ends with '/'. Provide a filename in the URL path, e.g. PUT /files/folder/file.txt",
			})
			return
		}
		rawPath = path.Join(rawPath, path.Base(fname))
	}

	vpath, err := fsutil.CleanVirtualPath(rawPath)
	if err != nil || vpath == "/" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid target path"})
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
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		// Handle `curl -T file.txt https://host/files/existingdir` cleanly if Content-Disposition carries filename.
		fname := extractFilenameFromCD(r.Header.Get("Content-Disposition"))
		if fname == "" {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": "Target is a directory. Include the filename, e.g. PUT /files" + cleanV + "/filename.ext",
			})
			return
		}
		abs, cleanV, err = fsutil.ResolveSafe(s.cfg.DataDir, path.Join(cleanV, path.Base(fname)), s.cfg.AllowDotfiles)
		if err != nil {
			s.mapPathErr(w, err)
			return
		}
	}

	di := fsutil.GetDiskInfo(s.cfg.DataDir)
	if r.ContentLength > 0 && r.ContentLength > s.cfg.MaxUpload {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "File exceeds max upload limit"})
		return
	}
	if di.Free > 0 && r.ContentLength > 0 && uint64(r.ContentLength) > di.Free-64*(1<<20) {
		writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "Not enough free disk space"})
		return
	}

	written, err := fsutil.AtomicWriteStream(abs, r.Body, s.cfg.MaxUpload)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.bytesUpload.Add(written)
	s.store.LogAudit(p.Actor, "upload", cleanV, s.clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":   true,
		"path": cleanV,
		"size": written,
	})
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	rest := r.PathValue("rest")
	vpath, err := fsutil.CleanVirtualPath(rest)
	if err != nil || vpath == "/" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Cannot delete root directory"})
		return
	}
	p, ok := s.requireDelete(w, r, vpath)
	if !ok {
		return
	}
	abs, cleanV, err := fsutil.ResolveSafe(s.cfg.DataDir, vpath, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	if _, err := os.Lstat(abs); err != nil {
		s.mapPathErr(w, err)
		return
	}
	if err := os.RemoveAll(abs); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.store.LogAudit(p.Actor, "delete", cleanV, s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": cleanV})
}

func contentDispositionAttachment(filename string) string {
	safeASCII := strings.Map(func(r rune) rune {
		if r < 0x20 || r == '"' || r == '\\' || r > 0x7e {
			return '_'
		}
		return r
	}, filename)
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, safeASCII, url.PathEscape(filename))
}

func extractFilenameFromCD(cd string) string {
	if cd == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(cd)
	if err == nil {
		if fn := params["filename"]; fn != "" {
			return fn
		}
	}
	return ""
}

type countingResponseWriter struct {
	http.ResponseWriter
	counter interface{ Add(int64) int64 }
}

func (c *countingResponseWriter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	if n > 0 {
		c.counter.Add(int64(n))
	}
	return n, err
}

func (c *countingResponseWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
