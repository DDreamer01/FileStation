package server

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/filestation-v2/filestation/internal/auth"
	"github.com/filestation-v2/filestation/internal/fsutil"
	"github.com/filestation-v2/filestation/internal/store"
)

func (s *Server) handleSharesList(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	shares, err := s.store.ListShares()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": shares})
}

func (s *Server) handleSharesCreate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var body struct {
		Path         string `json:"path"`
		Password     string `json:"password"`
		ExpiresHours int64  `json:"expires_hours"`
		MaxDownloads int64  `json:"max_downloads"`
		AllowUpload  bool   `json:"allow_upload"`
		Note         string `json:"note"`
	}
	if err := readJSON(r, &body, 8192); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	vpath, err := fsutil.CleanVirtualPath(body.Path)
	if err != nil {
		s.mapPathErr(w, err)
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

	rawToken, tokenHash := auth.RandomToken("", 18)
	var passHash string
	if body.Password != "" {
		h, err := auth.HashPassword(body.Password)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		passHash = h
	}
	var exp *int64
	if body.ExpiresHours > 0 {
		v := time.Now().Add(time.Duration(body.ExpiresHours) * time.Hour).Unix()
		exp = &v
	}
	sh := &store.Share{
		TokenHash:    tokenHash,
		Token:        rawToken,
		Path:         cleanV,
		IsDir:        info.IsDir(),
		PasswordHash: passHash,
		AllowUpload:  info.IsDir() && body.AllowUpload,
		MaxDownloads: max(0, body.MaxDownloads),
		ExpiresAt:    exp,
		Note:         strings.TrimSpace(body.Note),
	}
	if err := s.store.CreateShare(sh); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	sh.PasswordHash = ""
	s.store.LogAudit(p.Actor, "share_create", cleanV, s.clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]any{
		"share": sh,
		"url":   s.shareURL(r, rawToken),
	})
}

func (s *Server) handleSharesDelete(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid share id"})
		return
	}
	if err := s.store.DeleteShare(id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	s.store.LogAudit(p.Actor, "share_delete", fmt.Sprintf("#%d", id), s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) shareURL(r *http.Request, token string) string {
	if s.cfg.BaseURL != "" {
		return s.cfg.BaseURL + "/s/" + token
	}
	scheme := "http"
	if s.isSecureRequest(r) {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/s/%s", scheme, r.Host, token)
}

func (s *Server) verifyShareAccess(w http.ResponseWriter, r *http.Request, token string) (*store.Share, bool) {
	sh, err := s.store.GetShareByHash(auth.HashToken(token))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Share link not found or expired"})
		return nil, false
	}
	if sh.MaxDownloads > 0 && sh.Downloads >= sh.MaxDownloads {
		writeJSON(w, http.StatusGone, map[string]string{"error": "Share download limit reached"})
		return nil, false
	}
	if sh.HasPassword {
		cookieName := shareCookiePrefix + sh.TokenHash[:12]
		if c, err := r.Cookie(cookieName); err == nil && auth.ConstantEqual(c.Value, sh.TokenHash[:24]) {
			return sh, true
		}
		return sh, false
	}
	return sh, true
}

func (s *Server) handleShareAccess(w http.ResponseWriter, r *http.Request) {
	// Serve the SPA for /s/{token} so browsers get a polished share view; raw curl gets the file directly.
	ua := strings.ToLower(r.UserAgent())
	if strings.Contains(ua, "curl/") || strings.Contains(ua, "wget/") {
		s.handleShareDownload(w, r)
		return
	}
	s.handleSPA(w, r)
}

func (s *Server) handleShareAuth(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	ip := s.clientIP(r)
	if !s.limiter.Allow("share:" + ip) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many attempts"})
		return
	}
	sh, err := s.store.GetShareByHash(auth.HashToken(token))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Share link not found or expired"})
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &body, 4096); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	if sh.HasPassword && !auth.VerifyPassword(body.Password, sh.PasswordHash) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Incorrect password"})
		return
	}
	s.limiter.Reset("share:" + ip)
	http.SetCookie(w, &http.Cookie{
		Name:     shareCookiePrefix + sh.TokenHash[:12],
		Value:    sh.TokenHash[:24],
		Path:     "/s/" + token,
		HttpOnly: true,
		Secure:   s.cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   86400,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleShareList(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	sh, authed := s.verifyShareAccess(w, r, token)
	if sh == nil {
		return
	}
	if !authed {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"password_required": true,
			"note":              sh.Note,
		})
		return
	}
	absRoot, _, err := fsutil.ResolveSafe(s.cfg.DataDir, sh.Path, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	rootInfo, err := os.Stat(absRoot)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	if !sh.IsDir {
		writeJSON(w, http.StatusOK, map[string]any{
			"is_dir":       false,
			"name":         rootInfo.Name(),
			"size":         rootInfo.Size(),
			"modified":     rootInfo.ModTime().Unix(),
			"category":     fsutil.Category(rootInfo.Name(), false),
			"note":         sh.Note,
			"allow_upload": false,
		})
		return
	}

	subReq := r.URL.Query().Get("sub")
	subClean, err := fsutil.CleanVirtualPath(subReq)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	targetV := path.Join(sh.Path, subClean)
	targetAbs, _, err := fsutil.ResolveSafe(s.cfg.DataDir, targetV, s.cfg.AllowDotfiles)
	if err != nil || !fsutil.PrefixAllowed(targetV, sh.Path) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid share subpath"})
		return
	}
	des, err := os.ReadDir(targetAbs)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	entries := make([]Entry, 0, len(des))
	for _, de := range des {
		if !s.cfg.AllowDotfiles && strings.HasPrefix(de.Name(), ".") {
			continue
		}
		if de.Type()&os.ModeSymlink != 0 {
			continue
		}
		fi, err := de.Info()
		if err != nil {
			continue
		}
		ent := Entry{
			Name:     de.Name(),
			Path:     path.Join(subClean, de.Name()),
			Type:     "file",
			Category: fsutil.Category(de.Name(), de.IsDir()),
			Size:     fi.Size(),
			Modified: fi.ModTime().Unix(),
		}
		if de.IsDir() {
			ent.Type = "dir"
			ent.Size = 0
		} else {
			ent.Ext = strings.ToLower(filepath.Ext(de.Name()))
		}
		entries = append(entries, ent)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Type != entries[j].Type {
			return entries[i].Type == "dir"
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"is_dir":       true,
		"name":         rootInfo.Name(),
		"sub":          subClean,
		"entries":      entries,
		"note":         sh.Note,
		"allow_upload": sh.AllowUpload,
	})
}

func (s *Server) handleShareDownload(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	sh, authed := s.verifyShareAccess(w, r, token)
	if sh == nil {
		return
	}
	if !authed {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"password_required": true})
		return
	}
	rest := r.PathValue("rest")
	targetV := sh.Path
	if sh.IsDir && rest != "" {
		subClean, err := fsutil.CleanVirtualPath(rest)
		if err != nil {
			s.mapPathErr(w, err)
			return
		}
		targetV = path.Join(sh.Path, subClean)
		if !fsutil.PrefixAllowed(targetV, sh.Path) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid path"})
			return
		}
	}
	abs, _, err := fsutil.ResolveSafe(s.cfg.DataDir, targetV, s.cfg.AllowDotfiles)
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
		_ = s.store.IncrementShareDownload(sh.ID)
		s.streamZip(w, info.Name()+".zip", []string{abs})
		return
	}
	if r.URL.Query().Get("thumb") != "" {
		outPath, err := s.thumbs.Get(r.Context(), abs, 320)
		if err != nil {
			http.Error(w, "No thumbnail", http.StatusNotFound)
			return
		}
		f, err := os.Open(outPath)
		if err != nil {
			http.Error(w, "No thumbnail", http.StatusNotFound)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeContent(w, r, "thumb.jpg", st.ModTime(), f)
		return
	}
	isPreview := r.URL.Query().Get("preview") == "1"
	if !isPreview && r.Header.Get("Range") == "" {
		_ = s.store.IncrementShareDownload(sh.ID)
	}
	s.serveFileSafe(w, r, abs, info, isPreview)
}

func (s *Server) handleShareUpload(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	sh, authed := s.verifyShareAccess(w, r, token)
	if sh == nil {
		return
	}
	if !authed {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"password_required": true})
		return
	}
	if !sh.IsDir || !sh.AllowUpload {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Uploads not permitted on this share"})
		return
	}
	subClean, err := fsutil.CleanVirtualPath(r.PathValue("rest"))
	if err != nil || subClean == "/" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Filename required"})
		return
	}
	targetV := path.Join(sh.Path, subClean)
	if !fsutil.PrefixAllowed(targetV, sh.Path) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid path"})
		return
	}
	abs, cleanV, err := fsutil.ResolveSafe(s.cfg.DataDir, targetV, s.cfg.AllowDotfiles)
	if err != nil {
		s.mapPathErr(w, err)
		return
	}
	written, err := fsutil.AtomicWriteStream(abs, r.Body, s.cfg.MaxUpload)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.bytesUpload.Add(written)
	s.store.LogAudit("share:"+sh.TokenHash[:8], "upload", cleanV, s.clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "size": written})
}
