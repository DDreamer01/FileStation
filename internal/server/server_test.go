package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/filestation-v2/filestation/internal/config"
	"github.com/filestation-v2/filestation/internal/store"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server, string) {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "files")
	stateDir := filepath.Join(root, "state")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Listen:        ":0",
		DataDir:       dataDir,
		StateDir:      stateDir,
		MaxUpload:     50 << 20,
		MaxZipBytes:   50 << 20,
		ThumbWorkers:  1,
		ThumbMaxMB:    64,
		AllowDotfiles: false,
	}
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	webFS := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><body>ok</body></html>")}}
	srv, err := New(cfg, st, webFS, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts, dataDir
}

func doReq(t *testing.T, ts *httptest.Server, method, path string, body io.Reader, headers map[string]string, cookies []*http.Cookie) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestEndToEndSecurityAndFlows(t *testing.T) {
	_, ts, dataDir := newTestServer(t)

	// 1. Setup admin account once; second call must return 409.
	res := doReq(t, ts, "POST", "/api/v1/auth/setup", strings.NewReader(`{"username":"admin","password":"strongpassword"}`), map[string]string{"Content-Type": "application/json"}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("expected 201 setup, got %d", res.StatusCode)
	}
	adminCookies := res.Cookies()
	res.Body.Close()

	res = doReq(t, ts, "POST", "/api/v1/auth/setup", strings.NewReader(`{"username":"evil","password":"strongpassword"}`), map[string]string{"Content-Type": "application/json"}, nil)
	if res.StatusCode != 409 {
		t.Fatalf("expected 409 duplicate setup, got %d", res.StatusCode)
	}
	res.Body.Close()

	// 2. Unauthenticated list/read must return 401.
	res = doReq(t, ts, "GET", "/api/v1/list?path=/", nil, nil, nil)
	if res.StatusCode != 401 {
		t.Fatalf("expected 401 unauth list, got %d", res.StatusCode)
	}
	res.Body.Close()

	// 3. Seed a dotfile and an escaping symlink directly on disk.
	_ = os.WriteFile(filepath.Join(dataDir, ".secret"), []byte("topsecret"), 0o600)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	_ = os.WriteFile(outside, []byte("escaped"), 0o600)
	_ = os.Symlink(outside, filepath.Join(dataDir, "escape_link.txt"))

	// Direct dotfile GET must be 403.
	res = doReq(t, ts, "GET", "/files/.secret", nil, nil, adminCookies)
	if res.StatusCode != 403 {
		t.Fatalf("expected 403 dotfile read, got %d", res.StatusCode)
	}
	res.Body.Close()

	// Traversal & symlink escape must be 403.
	res = doReq(t, ts, "GET", "/files/escape_link.txt", nil, nil, adminCookies)
	if res.StatusCode != 403 {
		t.Fatalf("expected 403 symlink escape, got %d", res.StatusCode)
	}
	res.Body.Close()

	res = doReq(t, ts, "GET", "/files/%2e%2e/etc/passwd", nil, nil, adminCookies)
	if res.StatusCode != 403 && res.StatusCode != 404 {
		t.Fatalf("expected 403/404 traversal, got %d", res.StatusCode)
	}
	res.Body.Close()

	// 4. Atomic PUT including same-size overwrite (regression test for local FileStation v1 bug!).
	res = doReq(t, ts, "PUT", "/files/flag.txt", strings.NewReader("true"), nil, adminCookies)
	if res.StatusCode != 201 {
		t.Fatalf("expected 201 put, got %d", res.StatusCode)
	}
	res.Body.Close()
	res = doReq(t, ts, "PUT", "/files/flag.txt", strings.NewReader("nope"), nil, adminCookies)
	if res.StatusCode != 201 {
		t.Fatalf("expected 201 same-size overwrite, got %d", res.StatusCode)
	}
	res.Body.Close()
	res = doReq(t, ts, "GET", "/files/flag.txt?preview=1", nil, nil, adminCookies)
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(got) != "nope" {
		t.Fatalf("expected overwritten content 'nope', got %q", string(got))
	}

	// 5. Active content (.html/.svg) must carry Content-Security-Policy: sandbox.
	res = doReq(t, ts, "PUT", "/files/xss.html", strings.NewReader("<script>alert(1)</script>"), nil, adminCookies)
	res.Body.Close()
	res = doReq(t, ts, "GET", "/files/xss.html?preview=1", nil, nil, adminCookies)
	csp := res.Header.Get("Content-Security-Policy")
	res.Body.Close()
	if !strings.Contains(csp, "sandbox") {
		t.Fatalf("expected sandbox CSP on HTML preview, got %q", csp)
	}

	// 6. Resumable upload with SHA-256 verification.
	payload := bytes.Repeat([]byte("0123456789abcdef"), 1024) // 16 KiB
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	createBody, _ := json.Marshal(map[string]any{"path": "/chunks/test.bin", "size": len(payload), "sha256": hexSum})
	res = doReq(t, ts, "POST", "/api/v1/uploads", bytes.NewReader(createBody), map[string]string{"Content-Type": "application/json"}, adminCookies)
	if res.StatusCode != 201 {
		t.Fatalf("expected 201 upload create, got %d", res.StatusCode)
	}
	var created struct{ ID string }
	_ = json.NewDecoder(res.Body).Decode(&created)
	res.Body.Close()

	// Send first half.
	res = doReq(t, ts, "PATCH", "/api/v1/uploads/"+created.ID, bytes.NewReader(payload[:8192]), map[string]string{"Upload-Offset": "0"}, adminCookies)
	if res.StatusCode != 200 {
		t.Fatalf("expected 200 chunk 1, got %d", res.StatusCode)
	}
	res.Body.Close()

	// Query authoritative offset via HEAD.
	res = doReq(t, ts, "HEAD", "/api/v1/uploads/"+created.ID, nil, nil, adminCookies)
	off, _ := strconv.Atoi(res.Header.Get("Upload-Offset"))
	res.Body.Close()
	if off != 8192 {
		t.Fatalf("expected offset 8192, got %d", off)
	}

	// Send second half.
	res = doReq(t, ts, "PATCH", "/api/v1/uploads/"+created.ID, bytes.NewReader(payload[8192:]), map[string]string{"Upload-Offset": "8192"}, adminCookies)
	if res.StatusCode != 201 {
		t.Fatalf("expected 201 final chunk, got %d", res.StatusCode)
	}
	res.Body.Close()

	// Verify byte-range read.
	res = doReq(t, ts, "GET", "/files/chunks/test.bin?preview=1", nil, map[string]string{"Range": "bytes=0-15"}, adminCookies)
	rngBody, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 206 || string(rngBody) != "0123456789abcdef" {
		t.Fatalf("range read failed: status=%d body=%q", res.StatusCode, string(rngBody))
	}

	// 7. Scoped API token enforces prefix and permission boundaries.
	tokBody := `{"name":"agent","scope_path":"/agent","can_read":true,"can_write":true,"can_delete":false}`
	res = doReq(t, ts, "POST", "/api/v1/tokens", strings.NewReader(tokBody), map[string]string{"Content-Type": "application/json"}, adminCookies)
	if res.StatusCode != 201 {
		t.Fatalf("expected 201 token create, got %d", res.StatusCode)
	}
	var tokResp struct{ RawToken string `json:"raw_token"` }
	_ = json.NewDecoder(res.Body).Decode(&tokResp)
	res.Body.Close()
	bearer := map[string]string{"Authorization": "Bearer " + tokResp.RawToken}

	// Allowed write inside /agent.
	res = doReq(t, ts, "PUT", "/files/agent/report.txt", strings.NewReader("ok"), nil, nil)
	if res.StatusCode != 401 {
		t.Fatalf("expected 401 without token, got %d", res.StatusCode)
	}
	res.Body.Close()
	res = doReq(t, ts, "PUT", "/files/agent/report.txt", strings.NewReader("ok"), bearer, nil)
	if res.StatusCode != 201 {
		t.Fatalf("expected 201 scoped write, got %d", res.StatusCode)
	}
	res.Body.Close()

	// Denied write outside /agent and denied delete inside /agent.
	res = doReq(t, ts, "PUT", "/files/other/nope.txt", strings.NewReader("no"), bearer, nil)
	if res.StatusCode != 403 {
		t.Fatalf("expected 403 out-of-scope write, got %d", res.StatusCode)
	}
	res.Body.Close()
	res = doReq(t, ts, "DELETE", "/files/agent/report.txt", nil, bearer, nil)
	if res.StatusCode != 403 {
		t.Fatalf("expected 403 delete without permission, got %d", res.StatusCode)
	}
	res.Body.Close()

	// 8. Streaming ZIP excludes dotfiles and symlinks.
	res = doReq(t, ts, "POST", "/api/v1/archive", strings.NewReader(`{"paths":["/"]}`), map[string]string{"Content-Type": "application/json"}, adminCookies)
	if res.StatusCode != 200 {
		t.Fatalf("expected 200 archive create, got %d", res.StatusCode)
	}
	var arcResp struct{ Key string }
	_ = json.NewDecoder(res.Body).Decode(&arcResp)
	res.Body.Close()
	res = doReq(t, ts, "GET", "/api/v1/archive/"+arcResp.Key, nil, nil, adminCookies)
	zipBytes, _ := io.ReadAll(res.Body)
	res.Body.Close()
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("invalid zip: %v", err)
	}
	for _, zf := range zr.File {
		if strings.Contains(zf.Name, ".secret") || strings.Contains(zf.Name, "escape_link") {
			t.Fatalf("zip leaked forbidden entry: %s", zf.Name)
		}
	}

	// 9. Password-protected share link works end-to-end.
	res = doReq(t, ts, "POST", "/api/v1/shares", strings.NewReader(`{"path":"/agent/report.txt","password":"sharepass","expires_hours":24}`), map[string]string{"Content-Type": "application/json"}, adminCookies)
	if res.StatusCode != 201 {
		t.Fatalf("expected 201 share create, got %d", res.StatusCode)
	}
	var shResp struct {
		Share struct{ Token string }
	}
	_ = json.NewDecoder(res.Body).Decode(&shResp)
	res.Body.Close()

	res = doReq(t, ts, "GET", "/s/"+shResp.Share.Token+"/dl", nil, nil, nil)
	if res.StatusCode != 401 {
		t.Fatalf("expected 401 locked share, got %d", res.StatusCode)
	}
	res.Body.Close()

	res = doReq(t, ts, "POST", "/s/"+shResp.Share.Token+"/auth", strings.NewReader(`{"password":"sharepass"}`), map[string]string{"Content-Type": "application/json"}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("expected 200 share auth, got %d", res.StatusCode)
	}
	shareCookies := res.Cookies()
	res.Body.Close()

	res = doReq(t, ts, "GET", "/s/"+shResp.Share.Token+"/dl", nil, nil, shareCookies)
	sbody, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(sbody) != "ok" {
		t.Fatalf("unexpected share download: %d %q", res.StatusCode, string(sbody))
	}
}
