package server

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/filestation-v2/filestation/internal/auth"
	"github.com/filestation-v2/filestation/internal/fsutil"
)

type Entry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Type     string `json:"type"`
	Category string `json:"category"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	Ext      string `json:"ext,omitempty"`
	Children *int   `json:"children,omitempty"`
	HasDirs  *bool  `json:"has_dirs,omitempty"`
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	reqPath := r.URL.Query().Get("path")
	if reqPath == "" {
		reqPath = "/"
	}
	dirsOnly := r.URL.Query().Get("dirs") == "1" || r.URL.Query().Get("dirs") == "true"

	vpath, err := fsutil.CleanVirtualPath(reqPath)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	p, ok := s.requireRead(w, r, vpath)
	if !ok {
		return
	}
	abs, cleanV, err := fsutil.ResolveSafe(s.cfg.DataDir, vpath, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	info, err := os.Stat(abs)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	if !info.IsDir() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Path is not a directory"})
		return
	}

	dirEntries, err := os.ReadDir(abs)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}

	out := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if !s.cfg.AllowDotfiles && strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(abs, name)
		st, err := os.Lstat(full)
		if err != nil {
			continue
		}
		// Hide symlinks pointing outside DataDir.
		if st.Mode()&os.ModeSymlink != 0 && !fsutil.IsContained(s.cfg.DataDir, full) {
			continue
		}
		childV := path.Join(cleanV, name)
		if p.Token != nil && !fsutil.PrefixAllowed(childV, p.Token.ScopePath) && !fsutil.PrefixAllowed(p.Token.ScopePath, childV) {
			continue
		}
		isDir := st.IsDir()
		if st.Mode()&os.ModeSymlink != 0 {
			if targetInfo, err := os.Stat(full); err == nil {
				isDir = targetInfo.IsDir()
				st = targetInfo
			} else {
				continue
			}
		}
		if dirsOnly && !isDir {
			continue
		}
		ent := Entry{
			Name:     name,
			Path:     childV,
			Type:     "file",
			Category: fsutil.Category(name, isDir),
			Size:     st.Size(),
			Modified: st.ModTime().Unix(),
		}
		if isDir {
			ent.Type = "dir"
			ent.Size = 0
			if dirsOnly {
				hd := hasSubDir(full, s.cfg.AllowDotfiles)
				ent.HasDirs = &hd
			} else {
				cnt := countChildren(full, s.cfg.AllowDotfiles)
				ent.Children = &cnt
			}
		} else {
			ent.Ext = strings.ToLower(filepath.Ext(name))
		}
		out = append(out, ent)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type == "dir"
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})

	resp := map[string]any{
		"path":    cleanV,
		"entries": out,
	}
	if !dirsOnly {
		resp["disk"] = fsutil.GetDiskInfo(abs)
	}
	writeJSON(w, http.StatusOK, resp)
}

func countChildren(dir string, allowDotfiles bool) int {
	f, err := os.Open(dir)
	if err != nil {
		return 0
	}
	defer f.Close()
	entries, err := f.ReadDir(1000)
	if err != nil && len(entries) == 0 {
		return 0
	}
	cnt := 0
	for _, e := range entries {
		if !allowDotfiles && strings.HasPrefix(e.Name(), ".") {
			continue
		}
		cnt++
	}
	return cnt
}

func hasSubDir(dir string, allowDotfiles bool) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	entries, _ := f.ReadDir(500)
	for _, e := range entries {
		if !allowDotfiles && strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if e.IsDir() {
			return true
		}
	}
	return false
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"query": "", "results": []Entry{}})
		return
	}
	basePath := r.URL.Query().Get("path")
	if basePath == "" {
		basePath = "/"
	}
	vpath, err := fsutil.CleanVirtualPath(basePath)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	p, ok := s.requireRead(w, r, vpath)
	if !ok {
		return
	}
	abs, _, err := fsutil.ResolveSafe(s.cfg.DataDir, vpath, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}

	ql := strings.ToLower(q)
	results := make([]Entry, 0, 32)
	scanned := 0
	const maxScanned = 100000
	const maxResults = 200

	_ = filepath.WalkDir(abs, func(fp string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if fp == abs {
			return nil
		}
		name := d.Name()
		if !s.cfg.AllowDotfiles && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		scanned++
		if scanned >= maxScanned || len(results) >= maxResults {
			return filepath.SkipAll
		}
		if strings.Contains(strings.ToLower(name), ql) {
			rel, relErr := filepath.Rel(s.cfg.DataDir, fp)
			if relErr != nil {
				return nil
			}
			vp := "/" + filepath.ToSlash(rel)
			if p.Token != nil && !fsutil.PrefixAllowed(vp, p.Token.ScopePath) {
				return nil
			}
			st, stErr := d.Info()
			if stErr != nil {
				return nil
			}
			ent := Entry{
				Name:     name,
				Path:     vp,
				Type:     "file",
				Category: fsutil.Category(name, d.IsDir()),
				Size:     st.Size(),
				Modified: st.ModTime().Unix(),
			}
			if d.IsDir() {
				ent.Type = "dir"
				ent.Size = 0
			} else {
				ent.Ext = strings.ToLower(filepath.Ext(name))
			}
			results = append(results, ent)
		}
		return nil
	})

	writeJSON(w, http.StatusOK, map[string]any{"query": q, "results": results, "truncated": scanned >= maxScanned})
}

func (s *Server) handleDisk(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireRead(w, r, "/"); !ok {
		return
	}
	writeJSON(w, http.StatusOK, fsutil.GetDiskInfo(s.cfg.DataDir))
}

func (s *Server) handleMkdir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &body, 8192); err != nil || strings.TrimSpace(body.Path) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing path"})
		return
	}
	vpath, err := fsutil.CleanVirtualPath(body.Path)
	if err != nil || vpath == "/" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid path"})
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
	if _, err := os.Stat(abs); err == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Already exists"})
		return
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.store.LogAudit(p.Actor, "mkdir", cleanV, s.clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "path": cleanV})
}

func (s *Server) handleMove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := readJSON(r, &body, 8192); err != nil || body.From == "" || body.To == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing from/to"})
		return
	}
	srcV, err := fsutil.CleanVirtualPath(body.From)
	if err != nil || srcV == "/" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid source path"})
		return
	}
	dstV, err := fsutil.CleanVirtualPath(body.To)
	if err != nil || dstV == "/" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid destination path"})
		return
	}
	p, ok := s.requireWrite(w, r, srcV)
	if !ok {
		return
	}
	if _, ok := s.requireWrite(w, r, dstV); !ok {
		return
	}
	if strings.HasPrefix(dstV, srcV+"/") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Cannot move a folder into itself"})
		return
	}
	srcAbs, _, err := fsutil.ResolveSafe(s.cfg.DataDir, srcV, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	dstAbs, _, err := fsutil.ResolveSafe(s.cfg.DataDir, dstV, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	if _, err := os.Lstat(srcAbs); err != nil {
		s.mapPathErr(w, err)
		return
	}
	if _, err := os.Lstat(dstAbs); err == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Destination already exists"})
		return
	}
	if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := os.Rename(srcAbs, dstAbs); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.store.LogAudit(p.Actor, "move", srcV+" -> "+dstV, s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "from": srcV, "to": dstV})
}

func (s *Server) handleCopy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := readJSON(r, &body, 8192); err != nil || body.From == "" || body.To == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing from/to"})
		return
	}
	srcV, err := fsutil.CleanVirtualPath(body.From)
	if err != nil || srcV == "/" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid source path"})
		return
	}
	dstV, err := fsutil.CleanVirtualPath(body.To)
	if err != nil || dstV == "/" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid destination path"})
		return
	}
	if _, ok := s.requireRead(w, r, srcV); !ok {
		return
	}
	p, ok := s.requireWrite(w, r, dstV)
	if !ok {
		return
	}
	if strings.HasPrefix(dstV, srcV+"/") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Cannot copy a folder into itself"})
		return
	}
	srcAbs, _, err := fsutil.ResolveSafe(s.cfg.DataDir, srcV, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	dstAbs, _, err := fsutil.ResolveSafe(s.cfg.DataDir, dstV, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	if _, err := os.Lstat(dstAbs); err == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Destination already exists"})
		return
	}
	if err := fsutil.CopyFileOrDir(s.cfg.DataDir, srcAbs, dstAbs, s.cfg.AllowDotfiles); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.store.LogAudit(p.Actor, "copy", srcV+" -> "+dstV, s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "from": srcV, "to": dstV})
}

func (s *Server) handleBulkDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &body, 1<<20); err != nil || len(body.Paths) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "No paths specified"})
		return
	}
	deleted := make([]string, 0, len(body.Paths))
	errs := make([]map[string]string, 0)
	for _, raw := range body.Paths {
		vpath, err := fsutil.CleanVirtualPath(raw)
		if err != nil || vpath == "/" {
			errs = append(errs, map[string]string{"path": raw, "error": "Invalid path"})
			continue
		}
		p, ok := s.requireDelete(w, r, vpath)
		if !ok {
			return
		}
		abs, cleanV, err := fsutil.ResolveSafe(s.cfg.DataDir, vpath, s.cfg.AllowDotfiles)
		if err != nil {
			errs = append(errs, map[string]string{"path": raw, "error": err.Error()})
			continue
		}
		if err := os.RemoveAll(abs); err != nil {
			errs = append(errs, map[string]string{"path": raw, "error": err.Error()})
			continue
		}
		deleted = append(deleted, cleanV)
		s.store.LogAudit(p.Actor, "delete", cleanV, s.clientIP(r))
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted, "errors": errs})
}

func (s *Server) handleArchiveCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &body, 1<<20); err != nil || len(body.Paths) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "No paths specified"})
		return
	}
	resolved := make([]string, 0, len(body.Paths))
	for _, raw := range body.Paths {
		vpath, err := fsutil.CleanVirtualPath(raw)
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
		if _, err := os.Stat(abs); err != nil {
			s.mapPathErr(w, err)
			return
		}
		resolved = append(resolved, abs)
	}
	key, _ := auth.RandomToken("", 18)
	name := "download.zip"
	if len(resolved) == 1 {
		name = filepath.Base(resolved[0]) + ".zip"
	}
	s.archiveMu.Lock()
	s.archives[key] = &archiveTicket{paths: resolved, name: name, createdAt: time.Now()}
	s.archiveMu.Unlock()
	s.pruneArchives()
	writeJSON(w, http.StatusOK, map[string]any{"key": key, "filename": name})
}

func (s *Server) handleArchiveDownload(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	s.archiveMu.Lock()
	ticket, ok := s.archives[key]
	if ok {
		delete(s.archives, key)
	}
	s.archiveMu.Unlock()
	if !ok || time.Since(ticket.createdAt) > 5*time.Minute {
		writeJSON(w, http.StatusGone, map[string]string{"error": "Archive link expired or invalid"})
		return
	}
	s.streamZip(w, ticket.name, ticket.paths)
}

func (s *Server) streamZip(w http.ResponseWriter, filename string, paths []string) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", contentDispositionAttachment(filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	zw := zip.NewWriter(w)
	defer zw.Close()

	var totalBytes int64
	for _, rootPath := range paths {
		info, err := os.Lstat(rootPath)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if !fsutil.IsContained(s.cfg.DataDir, rootPath) {
			continue
		}
		if !info.IsDir() {
			if s.cfg.MaxZipBytes > 0 && totalBytes+info.Size() > s.cfg.MaxZipBytes {
				break
			}
			_ = addFileToZip(zw, rootPath, filepath.Base(rootPath), info)
			totalBytes += info.Size()
			continue
		}
		baseName := filepath.Base(rootPath)
		_ = filepath.WalkDir(rootPath, func(fp string, d fs.DirEntry, err error) error {
			if err != nil || fp == rootPath {
				return nil
			}
			if !s.cfg.AllowDotfiles && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 || d.IsDir() {
				return nil
			}
			if !fsutil.IsContained(s.cfg.DataDir, fp) {
				return nil
			}
			fi, fiErr := d.Info()
			if fiErr != nil {
				return nil
			}
			if s.cfg.MaxZipBytes > 0 && totalBytes+fi.Size() > s.cfg.MaxZipBytes {
				return filepath.SkipAll
			}
			rel, err := filepath.Rel(rootPath, fp)
			if err != nil {
				return nil
			}
			arcName := filepath.ToSlash(filepath.Join(baseName, rel))
			_ = addFileToZip(zw, fp, arcName, fi)
			totalBytes += fi.Size()
			return nil
		})
	}
	s.bytesServed.Add(totalBytes)
}

func addFileToZip(zw *zip.Writer, fsPath, arcName string, info os.FileInfo) error {
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = arcName
	hdr.Method = zip.Store // Zero-CPU streaming; most large files are already compressed media/archives.
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	f, err := os.Open(fsPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

func (s *Server) pruneArchives() {
	s.archiveMu.Lock()
	defer s.archiveMu.Unlock()
	for k, t := range s.archives {
		if time.Since(t.createdAt) > 5*time.Minute {
			delete(s.archives, k)
		}
	}
}

func (s *Server) handleAuditList(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	items, err := s.store.ListAudit(100)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": items})
}

func fmtHumanSize(n int64) string { return fsutil.HumanSize(n) }

var _ = fmt.Sprintf
