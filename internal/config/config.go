package config

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Listen        string `json:"listen"`
	DataDir       string `json:"data_dir"`        // Root directory served to users
	StateDir      string `json:"state_dir"`       // SQLite DB, thumbs, upload staging (outside DataDir by default)
	AdminUser     string `json:"admin_user"`      // Optional bootstrap admin username
	AdminPass     string `json:"admin_password"`  // Optional bootstrap admin password (prefer env FS_ADMIN_PASSWORD)
	AdminPassHash string `json:"admin_pass_hash"` // Optional pre-hashed Argon2id string
	PublicRead    bool   `json:"public_read"`     // Allow unauthenticated read/browse/download of DataDir
	AllowDotfiles bool   `json:"allow_dotfiles"`  // Allow accessing dotfiles across all endpoints
	MaxUpload     int64  `json:"max_upload"`      // Max single file upload size in bytes
	MaxZipBytes   int64  `json:"max_zip_bytes"`   // Soft cap on streaming zip total bytes (0 = unlimited)
	ThumbWorkers  int    `json:"thumb_workers"`   // Concurrent thumbnail generator workers
	ThumbMaxMB    int64  `json:"thumb_max_mb"`    // Max thumbnail cache size in MB
	TLSCert       string `json:"tls_cert"`        // Optional TLS cert chain path (hot-reloaded)
	TLSKey        string `json:"tls_key"`         // Optional TLS key path (hot-reloaded)
	AutoCertHost  string `json:"autocert_host"`   // Optional automatic Let's Encrypt domain (binds :443/:80)
	HTTPPort      int    `json:"http_redirect"`   // Optional HTTP redirect listener (e.g. :8080 when TLS enabled)
	TrustProxy    bool   `json:"trust_proxy"`     // Trust X-Forwarded-For / X-Forwarded-Proto from reverse proxy
	CookieSecure  *bool  `json:"cookie_secure"`   // Force Secure cookie flag (nil = auto based on TLS/proxy proto)
	BaseURL       string `json:"base_url"`        // Optional public origin used when copying share links
	AccelPrefix   string `json:"accel_prefix"`    // Optional Nginx X-Accel-Redirect internal prefix
	FFmpegPath    string `json:"ffmpeg_path"`     // Optional path to ffmpeg binary (auto-detected if empty)
	ConfigFile    string `json:"-"`
}

func Default() *Config {
	cwd, _ := os.Getwd()
	if cwd == "" {
		cwd = "."
	}
	return &Config{
		Listen:        ":8080",
		DataDir:       filepath.Join(cwd, "data"),
		StateDir:      filepath.Join(cwd, "state"),
		AdminUser:     "admin",
		PublicRead:    false,
		AllowDotfiles: false,
		MaxUpload:     10 << 30, // 10 GiB
		MaxZipBytes:   20 << 30, // 20 GiB
		ThumbWorkers:  2,
		ThumbMaxMB:    512,
		TrustProxy:    false,
	}
}

func Load(args []string) (*Config, error) {
	cfg := Default()

	fs := flag.NewFlagSet("filestation serve", flag.ContinueOnError)
	configPath := fs.String("config", os.Getenv("FS_CONFIG"), "Path to JSON config file")
	listen := fs.String("listen", "", "Listen address (env: FS_LISTEN, default :8080)")
	dataDir := fs.String("dir", "", "Root directory to serve (env: FS_DIR)")
	stateDir := fs.String("state-dir", "", "Directory for SQLite DB, thumbnails, and staging uploads (env: FS_STATE_DIR)")
	adminUser := fs.String("admin-user", "", "Bootstrap admin username (env: FS_ADMIN_USER)")
	adminPassHash := fs.String("admin-pass-hash", "", "Bootstrap admin Argon2id hash (env: FS_ADMIN_PASS_HASH)")
	publicRead := fs.Bool("public", false, "Allow unauthenticated read-only browsing and downloads (env: FS_PUBLIC)")
	allowDotfiles := fs.Bool("allow-dotfiles", false, "Allow access to dotfiles across all endpoints (env: FS_ALLOW_DOTFILES)")
	maxUploadStr := fs.String("max-upload", "", "Max upload size, e.g. 10G, 500M (env: FS_MAX_UPLOAD)")
	thumbWorkers := fs.Int("thumb-workers", 0, "Background thumbnail worker count (env: FS_THUMB_WORKERS)")
	thumbMaxMB := fs.Int64("thumb-max-mb", 0, "Max thumbnail cache size in MB (env: FS_THUMB_MAX_MB)")
	tlsCert := fs.String("tls-cert", "", "Path to TLS certificate chain PEM (hot-reloaded) (env: FS_TLS_CERT)")
	tlsKey := fs.String("tls-key", "", "Path to TLS private key PEM (hot-reloaded) (env: FS_TLS_KEY)")
	autoCert := fs.String("autocert-host", "", "Domain for built-in Let's Encrypt TLS (env: FS_AUTOCERT_HOST)")
	httpRedirect := fs.Int("http-redirect-port", 0, "Optional HTTP port redirecting to HTTPS (env: FS_HTTP_REDIRECT_PORT)")
	trustProxy := fs.Bool("trust-proxy", false, "Trust X-Forwarded-Proto and X-Forwarded-For headers (env: FS_TRUST_PROXY)")
	baseURL := fs.String("base-url", "", "Public base URL for generated links (env: FS_BASE_URL)")
	accelPrefix := fs.String("nginx-prefix", "", "Nginx X-Accel-Redirect internal URI prefix (env: FS_NGINX_PREFIX)")
	ffmpegPath := fs.String("ffmpeg", "", "Path to ffmpeg binary for video thumbnails (env: FS_FFMPEG)")

	// Pre-parse to read config file first so flags/env override JSON config cleanly.
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *configPath != "" {
		cfg.ConfigFile = *configPath
		raw, err := os.ReadFile(*configPath)
		if err != nil {
			return nil, fmt.Errorf("read config %s: %w", *configPath, err)
		}
		if err := json.Unmarshal(raw, cfg); err != nil {
			return nil, fmt.Errorf("parse config %s: %w", *configPath, err)
		}
	}

	// Environment overrides (avoid accepting plaintext password as CLI flag so it never leaks in /proc/cmdline).
	if v := os.Getenv("FS_LISTEN"); v != "" {
		cfg.Listen = v
	}
	if v := os.Getenv("FS_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("FS_STATE_DIR"); v != "" {
		cfg.StateDir = v
	}
	if v := os.Getenv("FS_ADMIN_USER"); v != "" {
		cfg.AdminUser = v
	}
	if v := os.Getenv("FS_ADMIN_PASSWORD"); v != "" {
		cfg.AdminPass = v
	}
	if v := os.Getenv("FS_ADMIN_PASS_HASH"); v != "" {
		cfg.AdminPassHash = v
	}
	if v := os.Getenv("FS_PUBLIC"); parseBool(v) {
		cfg.PublicRead = true
	}
	if v := os.Getenv("FS_ALLOW_DOTFILES"); parseBool(v) {
		cfg.AllowDotfiles = true
	}
	if v := os.Getenv("FS_MAX_UPLOAD"); v != "" {
		sz, err := ParseSize(v)
		if err != nil {
			return nil, fmt.Errorf("invalid FS_MAX_UPLOAD: %w", err)
		}
		cfg.MaxUpload = sz
	}
	if v := os.Getenv("FS_THUMB_WORKERS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.ThumbWorkers = n
		}
	}
	if v := os.Getenv("FS_THUMB_MAX_MB"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.ThumbMaxMB = n
		}
	}
	if v := os.Getenv("FS_TLS_CERT"); v != "" {
		cfg.TLSCert = v
	}
	if v := os.Getenv("FS_TLS_KEY"); v != "" {
		cfg.TLSKey = v
	}
	if v := os.Getenv("FS_AUTOCERT_HOST"); v != "" {
		cfg.AutoCertHost = v
	}
	if v := os.Getenv("FS_HTTP_REDIRECT_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.HTTPPort = n
		}
	}
	if v := os.Getenv("FS_TRUST_PROXY"); parseBool(v) {
		cfg.TrustProxy = true
	}
	if v := os.Getenv("FS_COOKIE_SECURE"); v != "" {
		b := parseBool(v)
		cfg.CookieSecure = &b
	}
	if v := os.Getenv("FS_BASE_URL"); v != "" {
		cfg.BaseURL = strings.TrimRight(v, "/")
	}
	if v := os.Getenv("FS_NGINX_PREFIX"); v != "" {
		cfg.AccelPrefix = v
	}
	if v := os.Getenv("FS_FFMPEG"); v != "" {
		cfg.FFmpegPath = v
	}

	// Explicit CLI flags override env and JSON config.
	if *listen != "" {
		cfg.Listen = *listen
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
	}
	if *stateDir != "" {
		cfg.StateDir = *stateDir
	}
	if *adminUser != "" {
		cfg.AdminUser = *adminUser
	}
	if *adminPassHash != "" {
		cfg.AdminPassHash = *adminPassHash
	}
	if *publicRead {
		cfg.PublicRead = true
	}
	if *allowDotfiles {
		cfg.AllowDotfiles = true
	}
	if *maxUploadStr != "" {
		sz, err := ParseSize(*maxUploadStr)
		if err != nil {
			return nil, fmt.Errorf("invalid --max-upload: %w", err)
		}
		cfg.MaxUpload = sz
	}
	if *thumbWorkers > 0 {
		cfg.ThumbWorkers = *thumbWorkers
	}
	if *thumbMaxMB > 0 {
		cfg.ThumbMaxMB = *thumbMaxMB
	}
	if *tlsCert != "" {
		cfg.TLSCert = *tlsCert
	}
	if *tlsKey != "" {
		cfg.TLSKey = *tlsKey
	}
	if *autoCert != "" {
		cfg.AutoCertHost = *autoCert
	}
	if *httpRedirect > 0 {
		cfg.HTTPPort = *httpRedirect
	}
	if *trustProxy {
		cfg.TrustProxy = true
	}
	if *baseURL != "" {
		cfg.BaseURL = strings.TrimRight(*baseURL, "/")
	}
	if *accelPrefix != "" {
		cfg.AccelPrefix = *accelPrefix
	}
	if *ffmpegPath != "" {
		cfg.FFmpegPath = *ffmpegPath
	}

	if err := cfg.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) NormalizeAndValidate() error {
	absData, err := filepath.Abs(c.DataDir)
	if err != nil {
		return fmt.Errorf("resolve data_dir: %w", err)
	}
	if err := os.MkdirAll(absData, 0o755); err != nil {
		return fmt.Errorf("create data_dir %s: %w", absData, err)
	}
	realData, err := filepath.EvalSymlinks(absData)
	if err != nil {
		return fmt.Errorf("eval symlinks data_dir: %w", err)
	}
	c.DataDir = realData

	absState, err := filepath.Abs(c.StateDir)
	if err != nil {
		return fmt.Errorf("resolve state_dir: %w", err)
	}
	if err := os.MkdirAll(absState, 0o700); err != nil {
		return fmt.Errorf("create state_dir %s: %w", absState, err)
	}
	realState, err := filepath.EvalSymlinks(absState)
	if err != nil {
		return fmt.Errorf("eval symlinks state_dir: %w", err)
	}
	c.StateDir = realState

	if c.StateDir == c.DataDir || strings.HasPrefix(c.StateDir, c.DataDir+string(os.PathSeparator)) {
		return errors.New("state_dir must not be inside data_dir (it stores the SQLite database and upload staging)")
	}
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return errors.New("both tls_cert and tls_key must be provided together")
	}
	if c.ThumbWorkers < 1 {
		c.ThumbWorkers = 1
	}
	if c.ThumbWorkers > 8 {
		c.ThumbWorkers = 8
	}
	if c.MaxUpload <= 0 {
		c.MaxUpload = 10 << 30
	}
	return nil
}

func (c *Config) HasTLS() bool {
	return (c.TLSCert != "" && c.TLSKey != "") || c.AutoCertHost != ""
}

func parseBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func ParseSize(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return 0, errors.New("empty size")
	}
	mults := []struct {
		suffix string
		mult   float64
	}{
		{"TIB", 1 << 40}, {"TB", 1 << 40}, {"T", 1 << 40},
		{"GIB", 1 << 30}, {"GB", 1 << 30}, {"G", 1 << 30},
		{"MIB", 1 << 20}, {"MB", 1 << 20}, {"M", 1 << 20},
		{"KIB", 1 << 10}, {"KB", 1 << 10}, {"K", 1 << 10},
		{"B", 1},
	}
	for _, m := range mults {
		if strings.HasSuffix(s, m.suffix) {
			num := strings.TrimSpace(strings.TrimSuffix(s, m.suffix))
			f, err := strconv.ParseFloat(num, 64)
			if err != nil || f <= 0 {
				return 0, fmt.Errorf("invalid size %q", s)
			}
			return int64(f * m.mult), nil
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	return n, nil
}
