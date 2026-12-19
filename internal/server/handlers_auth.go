package server

import (
	"net/http"
	"strings"

	"github.com/filestation-v2/filestation/internal/auth"
)

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	hasUsers, err := s.store.HasUsers()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	p := s.authenticate(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"needs_setup":    !hasUsers,
		"authenticated":  p.Authenticated,
		"is_admin":       p.IsAdmin,
		"actor":          p.Actor,
		"public_read":    s.cfg.PublicRead,
		"allow_dotfiles": s.cfg.AllowDotfiles,
		"max_upload":     s.cfg.MaxUpload,
		"has_ffmpeg":     s.thumbs.HasFFmpeg(),
		"csrf_token":     p.CSRFToken,
		"base_url":       s.cfg.BaseURL,
	})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	hasUsers, err := s.store.HasUsers()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if hasUsers {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Setup already completed"})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &body, 8192); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	if len(body.Username) < 2 || len(body.Password) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Username (>=2 chars) and password (>=6 chars) required"})
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	u, err := s.store.CreateUser(body.Username, hash, "admin")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.store.LogAudit("user:"+u.Username, "setup_admin", "/", s.clientIP(r))
	s.issueSessionCookie(w, r, u.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "username": u.Username})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.limiter.Allow("login:" + ip) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many login attempts, try again shortly"})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Next     string `json:"next"`
	}
	if err := readJSON(r, &body, 8192); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	u, err := s.store.GetUserByName(strings.TrimSpace(body.Username))
	if err != nil || !auth.VerifyPassword(body.Password, u.PasswordHash) {
		s.store.LogAudit("anon", "login_failed", body.Username, ip)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid username or password"})
		return
	}
	s.limiter.Reset("login:" + ip)
	s.store.LogAudit("user:"+u.Username, "login", "/", ip)
	csrf := s.issueSessionCookie(w, r, u.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"username":   u.Username,
		"csrf_token": csrf,
		"next":       auth.SafeRedirectTarget(body.Next),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = s.store.DeleteSession(auth.HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if p.UserID == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Requires user session"})
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := readJSON(r, &body, 8192); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	if len(body.NewPassword) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "New password must be at least 6 characters"})
		return
	}
	username := strings.TrimPrefix(p.Actor, "user:")
	u, err := s.store.GetUserByName(username)
	if err != nil || !auth.VerifyPassword(body.CurrentPassword, u.PasswordHash) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Current password is incorrect"})
		return
	}
	newHash, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.UpdateUserPassword(u.ID, newHash); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// Revoke all other sessions and issue a fresh one.
	_ = s.store.DeleteUserSessions(u.ID)
	csrf := s.issueSessionCookie(w, r, u.ID)
	s.store.LogAudit(p.Actor, "password_change", "/", s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "csrf_token": csrf})
}

func (s *Server) issueSessionCookie(w http.ResponseWriter, r *http.Request, userID int64) string {
	raw, hash := auth.RandomToken("", 32)
	csrf, _ := auth.RandomToken("", 16)
	_ = s.store.CreateSession(hash, userID, csrf, sessionTTL)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    raw,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
	})
	return csrf
}
