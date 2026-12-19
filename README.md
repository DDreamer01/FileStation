# FileStation v2

A fast, hardened, **single-binary** self-hosted web file manager and media hub built for both **humans and AI agents/scripts**.

- **Single static binary (`CGO_ENABLED=0`):** Go backend + embedded Preact/TypeScript web UI + pure-Go SQLite (`modernc.org/sqlite`). No runtime Node/Python dependencies, zero external CDN/font requests.
- **First-run setup wizard:** Start the binary and create your admin account in the browser (passwords hashed with Argon2id). Never accepts plaintext passwords on CLI flags.
- **Three auth primitives:** Admin sessions (Argon2id + HttpOnly/SameSite/Secure cookies + IP rate limit + same-origin check), **scoped Bearer API tokens** (prefix-locked read/write/delete for scripts & AI agents), and **expiring capability share links** (optional password, download cap, and folder drop-upload).
- **Atomic + resumable uploads:** Direct `curl -T` `PUT` uploads write to a temp file and atomically `rename()`. Browser uploads use a `POST`/`HEAD`/`PATCH` chunked protocol with true offset recovery and optional SHA-256 verification.
- **Fast media & downloads:** Kernel `sendfile` / HTTP `Range` / `ETag` via `http.ServeContent`, **streaming zero-buffer ZIP downloads**, background **image + video thumbnails** (`ffmpeg` optional) deduplicated with singleflight and bounded LRU cache.
- **Security by default:** Realpath jail rejecting traversal and escaping symlinks, dotfiles blocked across *all* endpoints (including direct `GET` and ZIP), `Content-Security-Policy: sandbox` on uploaded `.html`/`.svg`/`.xml` previews, escaped safe Markdown rendering, non-root hardened systemd unit & Docker image.

---

## Quick Start (3 Ways to Deploy)

### 1. Single Binary (Fastest — 10 seconds)
```bash
# Build from source
make build

# Run (open http://your-server:8080 to finish setup)
./dist/filestation serve --listen 0.0.0.0:8080 --dir /srv/files --state-dir /var/lib/filestation
```

Optional built-in Let's Encrypt HTTPS (requires DNS pointing to this server and ports 80/443 open):
```bash
./dist/filestation serve --listen :443 --autocert-host files.example.com --dir /srv/files --state-dir /var/lib/filestation
```

Optional existing TLS certificates (auto hot-reloaded on renewal — no restart needed):
```bash
./dist/filestation serve --listen :8443 --http-redirect-port 8080 \
  --tls-cert /etc/letsencrypt/live/files.example.com/fullchain.pem \
  --tls-key /etc/letsencrypt/live/files.example.com/privkey.pem \
  --dir /srv/files --state-dir /var/lib/filestation
```

### 2. Docker Compose (with optional automatic HTTPS via Caddy)
```bash
# HTTP on localhost:8080
docker compose up -d --build

# Or with automatic Let's Encrypt HTTPS
FS_DOMAIN=files.example.com FS_BASE_URL=https://files.example.com docker compose --profile https up -d --build
```

### 3. Hardened Non-Root Linux Systemd Installer
```bash
make build
sudo bash deploy/install.sh
```
This creates a dedicated `filestation` system user, keeps secrets in `/etc/filestation/filestation.env` (`0600`), enables `NoNewPrivileges`/`ProtectSystem=strict`/`ProtectHome=true`, and starts the service on boot.

---

## Configuration

Flags override environment variables, which override `--config config.json`. Run `filestation init-config > config.json` for a starter file, or `filestation hash-password` to generate an Argon2id hash.

| Flag | Env | Default | Description |
| :--- | :--- | :--- | :--- |
| `--listen` | `FS_LISTEN` | `:8080` | Bind address |
| `--dir` | `FS_DIR` | `./data` | Root directory served to users |
| `--state-dir` | `FS_STATE_DIR` | `./state` | SQLite DB, thumbnail cache, upload staging (must be outside `--dir`) |
| `--public` | `FS_PUBLIC` | `false` | Allow unauthenticated read-only browsing and downloads |
| `--allow-dotfiles` | `FS_ALLOW_DOTFILES` | `false` | Allow accessing dotfiles (blocked everywhere by default) |
| `--max-upload` | `FS_MAX_UPLOAD` | `10G` | Maximum single file upload size |
| `--thumb-workers` | `FS_THUMB_WORKERS` | `2` | Max concurrent thumbnail generators |
| `--thumb-max-mb` | `FS_THUMB_MAX_MB` | `512` | LRU thumbnail cache limit (MB) |
| `--tls-cert` / `--tls-key` | `FS_TLS_CERT` / `FS_TLS_KEY` | — | Hot-reloaded PEM certificate & key |
| `--autocert-host` | `FS_AUTOCERT_HOST` | — | Built-in Let's Encrypt HTTPS domain |
| `--trust-proxy` | `FS_TRUST_PROXY` | `false` | Trust `X-Forwarded-Proto` / `X-Forwarded-For` behind Caddy/Nginx |
| `--base-url` | `FS_BASE_URL` | — | Public origin for generated share links |
| `--nginx-prefix` | `FS_NGINX_PREFIX` | — | Optional Nginx `X-Accel-Redirect` offload prefix |
| — | `FS_ADMIN_PASSWORD` / `FS_ADMIN_PASS_HASH` | — | Optional headless bootstrap admin (otherwise use web setup wizard) |

---

## CLI / AI-Agent API

Create a prefix-scoped Bearer token in **API Tokens** inside the UI (e.g., `scope_path: /agent`, `read + write`):

```bash
HOST="https://files.example.com"
TOKEN="fs_..."

# Atomic upload
curl -H "Authorization: Bearer $TOKEN" -T report.mp4 "$HOST/files/agent/report.mp4"

# Download / Range stream / inline preview / thumbnail
curl -H "Authorization: Bearer $TOKEN" -O "$HOST/files/agent/report.mp4"
curl -H "Authorization: Bearer $TOKEN" -H "Range: bytes=0-1048575" "$HOST/files/agent/report.mp4?preview=1" -o head.mp4
curl -H "Authorization: Bearer $TOKEN" "$HOST/files/agent/report.mp4?thumb=sm" -o thumb.jpg

# List & search as JSON
curl -H "Authorization: Bearer $TOKEN" "$HOST/api/v1/list?path=/agent"
curl -H "Authorization: Bearer $TOKEN" "$HOST/api/v1/search?q=report&path=/agent"

# Delete (requires delete permission on token)
curl -H "Authorization: Bearer $TOKEN" -X DELETE "$HOST/files/agent/report.mp4"
```

Admin endpoints also accept `curl -u user:pass` (Basic Auth).

---

## Development & Tests

```bash
make build   # builds Vite/Preact UI and embeds into dist/filestation
make test    # runs end-to-end security & API integration tests with -race
make release # cross-compiles linux/amd64 and linux/arm64 static binaries
```
