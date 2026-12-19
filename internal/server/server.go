package server

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"github.com/filestation-v2/filestation/internal/auth"
	"github.com/filestation-v2/filestation/internal/config"
	"github.com/filestation-v2/filestation/internal/fsutil"
	"github.com/filestation-v2/filestation/internal/store"
	"github.com/filestation-v2/filestation/internal/thumbs"
)

const (
	sessionCookieName = "fs_session"
	sessionTTL        = 7 * 24 * time.Hour
	shareCookiePrefix = "fs_share_"
)

type Server struct {
	cfg      *config.Config
	store    *store.Store
	thumbs   *thumbs.Service
	limiter  *auth.RateLimiter
	logger   *slog.Logger
	mux      *http.ServeMux
	webFS    fs.FS
	startAt  time.Time
	uploadDir string

	reqTotal     atomic.Int64
	bytesServed  atomic.Int64
	bytesUpload  atomic.Int64
	activeReqs   atomic.Int64
	archiveMu    sync.Mutex
	archives     map[string]*archiveTicket
	certMu       sync.Mutex
	cachedCert   *tls.Certificate
	cachedCertMT time.Time
	cachedKeyMT  time.Time
}

type archiveTicket struct {
	paths     []string
	name      string
	createdAt time.Time
}

type Principal struct {
	Authenticated bool
	IsAdmin       bool
	Actor         string
	UserID        int64
	SessionHash   string
	CSRFToken     string
	Token         *store.APIToken
	IsPublicRead  bool
}

func New(cfg *config.Config, st *store.Store, webFS fs.FS, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stdout, nil))
	}
	th, err := thumbs.New(cfg.StateDir, cfg.FFmpegPath, cfg.ThumbWorkers, cfg.ThumbMaxMB)
	if err != nil {
		return nil, err
	}
	uploadDir := filepath.Join(cfg.StateDir, "uploads")
	if err := os.MkdirAll(uploadDir, 0o700); err != nil {
		return nil, err
	}
	s := &Server{
		cfg:       cfg,
		store:     st,
		thumbs:    th,
		limiter:   auth.NewRateLimiter(12, 5*time.Minute),
		logger:    logger,
		mux:       http.NewServeMux(),
		webFS:     webFS,
		startAt:   time.Now(),
		uploadDir: uploadDir,
		archives:  make(map[string]*archiveTicket),
	}
	s.routes()
	return s, nil
}

func (s *Server) StartMaintenance(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = s.store.PruneExpired()
				_, _ = s.store.PruneStaleUploads(48 * time.Hour)
				s.thumbs.Prune()
				s.pruneArchives()
			}
		}
	}()
}

func (s *Server) routes() {
	// Health & metrics
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /metrics", s.handleMetrics)

	// Auth & setup
	s.mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/v1/auth/setup", s.handleAuthSetup)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	s.mux.HandleFunc("POST /api/v1/auth/password", s.handleChangePassword)

	// Browsing & file operations
	s.mux.HandleFunc("GET /api/v1/list", s.handleList)
	s.mux.HandleFunc("GET /api/v1/search", s.handleSearch)
	s.mux.HandleFunc("GET /api/v1/disk", s.handleDisk)
	s.mux.HandleFunc("POST /api/v1/fs/mkdir", s.handleMkdir)
	s.mux.HandleFunc("POST /api/v1/fs/move", s.handleMove)
	s.mux.HandleFunc("POST /api/v1/fs/copy", s.handleCopy)
	s.mux.HandleFunc("POST /api/v1/fs/delete", s.handleBulkDelete)
	s.mux.HandleFunc("POST /api/v1/archive", s.handleArchiveCreate)
	s.mux.HandleFunc("GET /api/v1/archive/{key}", s.handleArchiveDownload)

	// Resumable chunked uploads
	s.mux.HandleFunc("POST /api/v1/uploads", s.handleUploadCreate)
	s.mux.HandleFunc("HEAD /api/v1/uploads/{id}", s.handleUploadStatus)
	s.mux.HandleFunc("GET /api/v1/uploads/{id}", s.handleUploadStatus)
	s.mux.HandleFunc("PATCH /api/v1/uploads/{id}", s.handleUploadPatch)
	s.mux.HandleFunc("DELETE /api/v1/uploads/{id}", s.handleUploadAbort)

	// Scoped API tokens (admin)
	s.mux.HandleFunc("GET /api/v1/tokens", s.handleTokensList)
	s.mux.HandleFunc("POST /api/v1/tokens", s.handleTokensCreate)
	s.mux.HandleFunc("DELETE /api/v1/tokens/{id}", s.handleTokensDelete)

	// Share links (admin + public capability route)
	s.mux.HandleFunc("GET /api/v1/shares", s.handleSharesList)
	s.mux.HandleFunc("POST /api/v1/shares", s.handleSharesCreate)
	s.mux.HandleFunc("DELETE /api/v1/shares/{id}", s.handleSharesDelete)
	s.mux.HandleFunc("GET /s/{token}", s.handleShareAccess)
	s.mux.HandleFunc("GET /s/{token}/", s.handleShareAccess)
	s.mux.HandleFunc("POST /s/{token}/auth", s.handleShareAuth)
	s.mux.HandleFunc("GET /s/{token}/dl", s.handleShareDownload)
	s.mux.HandleFunc("GET /s/{token}/dl/{rest...}", s.handleShareDownload)
	s.mux.HandleFunc("GET /s/{token}/list", s.handleShareList)
	s.mux.HandleFunc("PUT /s/{token}/up/{rest...}", s.handleShareUpload)

	// Audit log (admin)
	s.mux.HandleFunc("GET /api/v1/audit", s.handleAuditList)

	// Direct CLI/agent & media file endpoint (/files/<path>)
	s.mux.HandleFunc("GET /files/{rest...}", s.handleFileGet)
	s.mux.HandleFunc("HEAD /files/{rest...}", s.handleFileGet)
	s.mux.HandleFunc("PUT /files/{rest...}", s.handleFilePut)
	s.mux.HandleFunc("DELETE /files/{rest...}", s.handleFileDelete)

	// SPA static assets & fallback
	s.mux.HandleFunc("/", s.handleSPA)
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.reqTotal.Add(1)
		s.activeReqs.Add(1)
		defer s.activeReqs.Add(-1)

		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		if s.isSecureRequest(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if s.cfg.TrustProxy {
		proto := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]))
		return proto == "https"
	}
	return false
}

func (s *Server) cookieSecure(r *http.Request) bool {
	if s.cfg.CookieSecure != nil {
		return *s.cfg.CookieSecure
	}
	return s.isSecureRequest(r)
}

func (s *Server) clientIP(r *http.Request) string {
	return auth.ClientIP(r, s.cfg.TrustProxy)
}

func (s *Server) authenticate(r *http.Request) Principal {
	// 1. Bearer scoped API token
	if ah := r.Header.Get("Authorization"); strings.HasPrefix(ah, "Bearer ") {
		raw := strings.TrimSpace(strings.TrimPrefix(ah, "Bearer "))
		if raw != "" {
			t, err := s.store.LookupToken(auth.HashToken(raw))
			if err == nil {
				return Principal{
					Authenticated: true,
					IsAdmin:       false,
					Actor:         "token:" + t.Name,
					Token:         t,
				}
			}
		}
		return Principal{}
	}

	// 2. Basic Auth (convenient for curl -u user:pass)
	if ah := r.Header.Get("Authorization"); strings.HasPrefix(ah, "Basic ") {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(ah, "Basic ")))
		if err == nil {
			parts := strings.SplitN(string(decoded), ":", 2)
			if len(parts) == 2 {
				ip := s.clientIP(r)
				if s.limiter.Allow("basic:" + ip) {
					u, err := s.store.GetUserByName(parts[0])
					if err == nil && auth.VerifyPassword(parts[1], u.PasswordHash) {
						s.limiter.Reset("basic:" + ip)
						return Principal{
							Authenticated: true,
							IsAdmin:       u.Role == "admin",
							Actor:         "user:" + u.Username,
							UserID:        u.ID,
						}
					}
				}
			}
		}
		return Principal{}
	}

	// 3. Session cookie
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		hash := auth.HashToken(c.Value)
		sess, err := s.store.GetSession(hash)
		if err == nil {
			return Principal{
				Authenticated: true,
				IsAdmin:       sess.Role == "admin",
				Actor:         "user:" + sess.Username,
				UserID:        sess.UserID,
				SessionHash:   hash,
				CSRFToken:     sess.CSRFToken,
			}
		}
	}

	// 4. Optional public read-only fallback
	if s.cfg.PublicRead {
		return Principal{IsPublicRead: true, Actor: "public"}
	}
	return Principal{}
}

func (s *Server) requireRead(w http.ResponseWriter, r *http.Request, vpath string) (Principal, bool) {
	p := s.authenticate(r)
	if p.IsAdmin || p.IsPublicRead {
		return p, true
	}
	if p.Token != nil {
		if !p.Token.CanRead {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Token does not have read permission"})
			return Principal{}, false
		}
		if vpath == "" || fsutil.PrefixAllowed(vpath, p.Token.ScopePath) || fsutil.PrefixAllowed(p.Token.ScopePath, vpath) {
			return p, true
		}
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Token scope does not allow reading this path"})
		return Principal{}, false
	}
	s.writeUnauthorized(w, r)
	return Principal{}, false
}

func (s *Server) requireWrite(w http.ResponseWriter, r *http.Request, vpath string) (Principal, bool) {
	p := s.authenticate(r)
	if p.SessionHash != "" && !auth.CheckSameOrigin(r, s.cfg.TrustProxy) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Cross-origin request rejected"})
		return Principal{}, false
	}
	if p.IsAdmin {
		return p, true
	}
	if p.Token != nil {
		if !p.Token.CanWrite {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Token does not have write permission"})
			return Principal{}, false
		}
		if fsutil.PrefixAllowed(vpath, p.Token.ScopePath) {
			return p, true
		}
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Token scope does not allow writing this path"})
		return Principal{}, false
	}
	s.writeUnauthorized(w, r)
	return Principal{}, false
}

func (s *Server) requireDelete(w http.ResponseWriter, r *http.Request, vpath string) (Principal, bool) {
	p := s.authenticate(r)
	if p.SessionHash != "" && !auth.CheckSameOrigin(r, s.cfg.TrustProxy) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Cross-origin request rejected"})
		return Principal{}, false
	}
	if p.IsAdmin {
		return p, true
	}
	if p.Token != nil {
		if !p.Token.CanDelete {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Token does not have delete permission"})
			return Principal{}, false
		}
		if fsutil.PrefixAllowed(vpath, p.Token.ScopePath) {
			return p, true
		}
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Token scope does not allow deleting this path"})
		return Principal{}, false
	}
	s.writeUnauthorized(w, r)
	return Principal{}, false
}

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) (Principal, bool) {
	p := s.authenticate(r)
	if p.SessionHash != "" && r.Method != http.MethodGet && r.Method != http.MethodHead && !auth.CheckSameOrigin(r, s.cfg.TrustProxy) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Cross-origin request rejected"})
		return Principal{}, false
	}
	if p.IsAdmin {
		return p, true
	}
	if p.Authenticated {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Admin access required"})
		return Principal{}, false
	}
	s.writeUnauthorized(w, r)
	return Principal{}, false
}

func (s *Server) writeUnauthorized(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/files/") {
		w.Header().Set("WWW-Authenticate", `Basic realm="FileStation"`)
	}
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, dst any, maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBytes))
	return dec.Decode(dst)
}

func (s *Server) mapPathErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fsutil.ErrDotfile):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Hidden dotfiles are blocked"})
	case errors.Is(err, fsutil.ErrInvalidPath):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid path"})
	case errors.Is(err, os.ErrNotExist), errors.Is(err, sql.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"uptime": int64(time.Since(s.startAt).Seconds()),
		"ffmpeg": s.thumbs.HasFFmpeg(),
	})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.PublicRead {
		if _, ok := s.requireAdmin(w, r); !ok {
			return
		}
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintf(w, "filestation_uptime_seconds %d\n", int64(time.Since(s.startAt).Seconds()))
	fmt.Fprintf(w, "filestation_requests_total %d\n", s.reqTotal.Load())
	fmt.Fprintf(w, "filestation_active_requests %d\n", s.activeReqs.Load())
	fmt.Fprintf(w, "filestation_bytes_served_total %d\n", s.bytesServed.Load())
	fmt.Fprintf(w, "filestation_bytes_uploaded_total %d\n", s.bytesUpload.Load())
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Unknown API endpoint"})
		return
	}
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy",
		"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data: blob:; media-src 'self' blob:; font-src 'self' data:; "+
			"connect-src 'self'; frame-src 'self' blob:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")

	cleanPath := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(cleanPath, "/")
	if rel != "" && s.webFS != nil {
		if info, err := fs.Stat(s.webFS, rel); err == nil && !info.IsDir() {
			if strings.HasPrefix(rel, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.FileServerFS(s.webFS).ServeHTTP(w, r)
			return
		}
	}
	if s.webFS == nil {
		http.Error(w, "UI assets not embedded", http.StatusNotFound)
		return
	}
	indexBytes, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		http.Error(w, "index.html missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(indexBytes)
}

// TLSConfig returns a TLS config with either hot-reloaded PEM certs or automatic Let's Encrypt autocert.
func (s *Server) TLSConfig() (*tls.Config, *autocert.Manager, error) {
	if s.cfg.AutoCertHost != "" {
		certDir := filepath.Join(s.cfg.StateDir, "autocert")
		_ = os.MkdirAll(certDir, 0o700)
		m := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(s.cfg.AutoCertHost),
			Cache:      autocert.DirCache(certDir),
		}
		return m.TLSConfig(), m, nil
	}
	if s.cfg.TLSCert != "" && s.cfg.TLSKey != "" {
		// Validate initially so startup fails fast on bad cert paths.
		if _, err := s.getHotReloadedCert(nil); err != nil {
			return nil, nil, err
		}
		tc := &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: s.getHotReloadedCert,
			NextProtos:     []string{"h2", "http/1.1"},
		}
		return tc, nil, nil
	}
	return nil, nil, nil
}

func (s *Server) getHotReloadedCert(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
	cInfo, err := os.Stat(s.cfg.TLSCert)
	if err != nil {
		return nil, err
	}
	kInfo, err := os.Stat(s.cfg.TLSKey)
	if err != nil {
		return nil, err
	}
	s.certMu.Lock()
	defer s.certMu.Unlock()
	if s.cachedCert != nil && cInfo.ModTime().Equal(s.cachedCertMT) && kInfo.ModTime().Equal(s.cachedKeyMT) {
		return s.cachedCert, nil
	}
	cert, err := tls.LoadX509KeyPair(s.cfg.TLSCert, s.cfg.TLSKey)
	if err != nil {
		if s.cachedCert != nil {
			s.logger.Error("tls reload failed; keeping previous cert", "err", err)
			return s.cachedCert, nil
		}
		return nil, err
	}
	s.cachedCert = &cert
	s.cachedCertMT = cInfo.ModTime()
	s.cachedKeyMT = kInfo.ModTime()
	s.logger.Info("loaded TLS certificate", "cert", s.cfg.TLSCert)
	return s.cachedCert, nil
}
