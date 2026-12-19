package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/filestation-v2/filestation/internal/auth"
	"github.com/filestation-v2/filestation/internal/config"
	"github.com/filestation-v2/filestation/internal/fsutil"
	"github.com/filestation-v2/filestation/internal/server"
	"github.com/filestation-v2/filestation/internal/store"
	"github.com/filestation-v2/filestation/internal/webui"
)

const Version = "2.0.0"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "--version", "-v":
			fmt.Println("filestation v" + Version)
			return
		case "hash-password":
			runHashPassword()
			return
		case "init-config":
			runInitConfig()
			return
		case "help", "--help", "-h":
			printHelp()
			return
		case "serve":
			runServe(os.Args[2:])
			return
		}
	}
	runServe(os.Args[1:])
}

func printHelp() {
	fmt.Printf(`FileStation v%s — Single-binary self-hosted file manager & media hub

Usage:
  filestation [serve] [flags]    Start the server (default)
  filestation hash-password      Read a password from stdin and output an Argon2id hash
  filestation init-config        Print a starter config.json to stdout
  filestation version            Show version

Common flags:
  --listen :8080                 Listen address (env: FS_LISTEN)
  --dir ./data                   Directory to serve (env: FS_DIR)
  --state-dir ./state            SQLite DB, thumbnails, upload staging (env: FS_STATE_DIR)
  --public                       Allow unauthenticated read-only browsing/downloads
  --allow-dotfiles               Allow accessing dotfiles (blocked by default)
  --max-upload 10G               Max upload size (default 10G)
  --tls-cert /path/fullchain.pem Hot-reloaded TLS certificate chain
  --tls-key /path/privkey.pem    Hot-reloaded TLS private key
  --autocert-host example.com    Built-in automatic Let's Encrypt HTTPS
  --trust-proxy                  Trust X-Forwarded-Proto / X-Forwarded-For behind Caddy/Nginx
  --base-url https://host        Public origin used for generated share links
  --config /path/config.json     Load configuration from JSON file

Bootstrap admin via environment (never CLI args so passwords stay out of ps):
  FS_ADMIN_USER=admin FS_ADMIN_PASSWORD='strong-password' filestation --dir /srv/files
  (Or leave unset to complete the first-run web setup wizard in your browser.)
`, Version)
}

func runHashPassword() {
	fmt.Fprint(os.Stderr, "Enter password: ")
	r := bufio.NewReader(os.Stdin)
	line, err := r.ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintf(os.Stderr, "error reading password: %v\n", err)
		os.Exit(1)
	}
	pw := strings.TrimRight(line, "\r\n")
	hash, err := auth.HashPassword(pw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(hash)
}

func runInitConfig() {
	sample := map[string]any{
		"listen":         ":8080",
		"data_dir":       "/srv/filestation/files",
		"state_dir":      "/var/lib/filestation",
		"public_read":    false,
		"allow_dotfiles": false,
		"max_upload":     10 << 30,
		"thumb_workers":  2,
		"thumb_max_mb":   512,
		"trust_proxy":    true,
		"base_url":       "https://files.example.com",
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(sample)
}

func runServe(args []string) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load(args)
	if err != nil {
		logger.Error("config error", "err", err)
		os.Exit(1)
	}

	st, err := store.Open(cfg.StateDir)
	if err != nil {
		logger.Error("open state db failed", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	// Optional bootstrap admin via env/config hash (only runs when users table is empty).
	if cfg.AdminPassHash != "" {
		if err := st.UpsertBootstrapAdmin(cfg.AdminUser, cfg.AdminPassHash); err != nil {
			logger.Error("bootstrap admin failed", "err", err)
			os.Exit(1)
		}
	} else if cfg.AdminPass != "" {
		hash, err := auth.HashPassword(cfg.AdminPass)
		if err != nil {
			logger.Error("invalid FS_ADMIN_PASSWORD", "err", err)
			os.Exit(1)
		}
		if err := st.UpsertBootstrapAdmin(cfg.AdminUser, hash); err != nil {
			logger.Error("bootstrap admin failed", "err", err)
			os.Exit(1)
		}
	}
	hasUsers, _ := st.HasUsers()

	webFS, err := webui.FS()
	if err != nil {
		logger.Warn("embedded web UI unavailable", "err", err)
		webFS = nil
	}

	srv, err := server.New(cfg, st, webFS, logger)
	if err != nil {
		logger.Error("init server failed", "err", err)
		os.Exit(1)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	srv.StartMaintenance(ctx)

	tlsCfg, acmeMgr, err := srv.TLSConfig()
	if err != nil {
		logger.Error("tls config failed", "err", err)
		os.Exit(1)
	}

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		TLSConfig:         tlsCfg,
	}

	var redirectSrv *http.Server
	if acmeMgr != nil {
		redirectSrv = &http.Server{
			Addr:    ":80",
			Handler: acmeMgr.HTTPHandler(nil),
		}
		go func() {
			logger.Info("ACME HTTP-01 challenge listener active", "addr", ":80")
			if err := redirectSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("ACME HTTP listener error", "err", err)
			}
		}()
	} else if cfg.HTTPPort > 0 && cfg.HasTLS() {
		_, httpsPort, _ := net.SplitHostPort(cfg.Listen)
		redirectSrv = &http.Server{
			Addr: fmt.Sprintf(":%d", cfg.HTTPPort),
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				host := r.Host
				if h, _, err := net.SplitHostPort(host); err == nil {
					host = h
				}
				targetPort := ""
				if httpsPort != "" && httpsPort != "443" {
					targetPort = ":" + httpsPort
				}
				http.Redirect(w, r, "https://"+host+targetPort+r.URL.RequestURI(), http.StatusMovedPermanently)
			}),
		}
		go func() {
			logger.Info("HTTP->HTTPS redirect listener active", "addr", redirectSrv.Addr)
			if err := redirectSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("redirect listener error", "err", err)
			}
		}()
	}

	logger.Info("FileStation starting",
		"version", Version,
		"listen", cfg.Listen,
		"dir", cfg.DataDir,
		"state_dir", cfg.StateDir,
		"tls", cfg.HasTLS(),
		"public_read", cfg.PublicRead,
		"allow_dotfiles", cfg.AllowDotfiles,
		"max_upload", fsutil.HumanSize(cfg.MaxUpload),
		"needs_setup", !hasUsers,
	)

	errCh := make(chan error, 1)
	go func() {
		ln, err := net.Listen("tcp", cfg.Listen)
		if err != nil {
			errCh <- err
			return
		}
		if tlsCfg != nil {
			ln = tls.NewListener(ln, tlsCfg)
		}
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		logger.Error("server exited with error", "err", err)
		os.Exit(1)
	case <-ctx.Done():
		logger.Info("shutting down gracefully...")
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	if redirectSrv != nil {
		_ = redirectSrv.Shutdown(shutdownCtx)
	}
	logger.Info("stopped")
}
