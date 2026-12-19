package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/filestation-v2/filestation/internal/auth"
	"github.com/filestation-v2/filestation/internal/fsutil"
	"github.com/filestation-v2/filestation/internal/store"
)

func (s *Server) handleTokensList(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	tokens, err := s.store.ListTokens()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleTokensCreate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var body struct {
		Name        string `json:"name"`
		ScopePath   string `json:"scope_path"`
		CanRead     bool   `json:"can_read"`
		CanWrite    bool   `json:"can_write"`
		CanDelete   bool   `json:"can_delete"`
		ExpiresDays int64  `json:"expires_days"`
	}
	if err := readJSON(r, &body, 8192); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Token name is required"})
		return
	}
	if !body.CanRead && !body.CanWrite && !body.CanDelete {
		body.CanRead = true
	}
	scope, err := fsutil.CleanVirtualPath(body.ScopePath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid scope_path"})
		return
	}

	raw, hash := auth.RandomToken("fs_", 24)
	hint := raw[:min(11, len(raw))] + "..."
	var exp *int64
	if body.ExpiresDays > 0 {
		v := time.Now().Add(time.Duration(body.ExpiresDays) * 24 * time.Hour).Unix()
		exp = &v
	}

	tok := &store.APIToken{
		Name:       body.Name,
		TokenHash:  hash,
		PrefixHint: hint,
		ScopePath:  scope,
		CanRead:    body.CanRead,
		CanWrite:   body.CanWrite,
		CanDelete:  body.CanDelete,
		ExpiresAt:  exp,
	}
	if err := s.store.CreateToken(tok); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.store.LogAudit(p.Actor, "token_create", tok.Name+" ("+scope+")", s.clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":     tok,
		"raw_token": raw, // Returned once only; server stores only SHA-256 hash.
	})
}

func (s *Server) handleTokensDelete(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid token id"})
		return
	}
	if err := s.store.DeleteToken(id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	s.store.LogAudit(p.Actor, "token_delete", fmt.Sprintf("#%d", id), s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
