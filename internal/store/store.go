package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
	CreatedAt    int64  `json:"created_at"`
}

type Session struct {
	TokenHash string
	UserID    int64
	Username  string
	Role      string
	CSRFToken string
	CreatedAt int64
	ExpiresAt int64
}

type APIToken struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	TokenHash  string  `json:"-"`
	PrefixHint string  `json:"prefix_hint"`
	ScopePath  string  `json:"scope_path"`
	CanRead    bool    `json:"can_read"`
	CanWrite   bool    `json:"can_write"`
	CanDelete  bool    `json:"can_delete"`
	ExpiresAt  *int64  `json:"expires_at"`
	LastUsedAt *int64  `json:"last_used_at"`
	CreatedAt  int64   `json:"created_at"`
}

type Share struct {
	ID           int64  `json:"id"`
	TokenHash    string `json:"-"`
	Token        string `json:"token"`
	Path         string `json:"path"`
	IsDir        bool   `json:"is_dir"`
	HasPassword  bool   `json:"has_password"`
	PasswordHash string `json:"-"`
	AllowUpload  bool   `json:"allow_upload"`
	Downloads    int64  `json:"downloads"`
	MaxDownloads int64  `json:"max_downloads"`
	ExpiresAt    *int64 `json:"expires_at"`
	CreatedAt    int64  `json:"created_at"`
	Note         string `json:"note"`
}

type Upload struct {
	ID         string `json:"id"`
	TargetPath string `json:"target_path"`
	TempPath   string `json:"-"`
	TotalSize  int64  `json:"total_size"`
	Offset     int64  `json:"offset"`
	SHA256     string `json:"sha256,omitempty"`
	Overwrite  bool   `json:"overwrite"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

type AuditEvent struct {
	ID        int64  `json:"id"`
	Actor     string `json:"actor"`
	Action    string `json:"action"`
	Path      string `json:"path"`
	IP        string `json:"ip"`
	CreatedAt int64  `json:"created_at"`
}

func Open(stateDir string) (*Store, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(stateDir, "filestation.db")
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite WAL with a single writer connection avoids SQLITE_BUSY under load.
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT UNIQUE NOT NULL,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL DEFAULT 'admin',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	csrf_token TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_exp ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS api_tokens (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	token_hash TEXT UNIQUE NOT NULL,
	prefix_hint TEXT NOT NULL,
	scope_path TEXT NOT NULL DEFAULT '/',
	can_read INTEGER NOT NULL DEFAULT 1,
	can_write INTEGER NOT NULL DEFAULT 0,
	can_delete INTEGER NOT NULL DEFAULT 0,
	expires_at INTEGER,
	last_used_at INTEGER,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS shares (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	token_hash TEXT UNIQUE NOT NULL,
	token TEXT NOT NULL,
	path TEXT NOT NULL,
	is_dir INTEGER NOT NULL DEFAULT 0,
	password_hash TEXT NOT NULL DEFAULT '',
	allow_upload INTEGER NOT NULL DEFAULT 0,
	downloads INTEGER NOT NULL DEFAULT 0,
	max_downloads INTEGER NOT NULL DEFAULT 0,
	expires_at INTEGER,
	created_at INTEGER NOT NULL,
	note TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS uploads (
	id TEXT PRIMARY KEY,
	target_path TEXT NOT NULL,
	temp_path TEXT NOT NULL,
	total_size INTEGER NOT NULL,
	offset INTEGER NOT NULL DEFAULT 0,
	sha256 TEXT NOT NULL DEFAULT '',
	overwrite INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_log (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	actor TEXT NOT NULL,
	action TEXT NOT NULL,
	path TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_time ON audit_log(created_at DESC);
`
	_, err := s.db.Exec(schema)
	return err
}

func (s *Store) HasUsers() (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM users`).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) CreateUser(username, passwordHash, role string) (*User, error) {
	now := time.Now().Unix()
	res, err := s.db.Exec(`INSERT INTO users(username, password_hash, role, created_at) VALUES(?,?,?,?)`,
		username, passwordHash, role, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &User{ID: id, Username: username, PasswordHash: passwordHash, Role: role, CreatedAt: now}, nil
}

func (s *Store) GetUserByName(username string) (*User, error) {
	var u User
	err := s.db.QueryRow(`SELECT id, username, password_hash, role, created_at FROM users WHERE username=?`, username).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) UpdateUserPassword(userID int64, passwordHash string) error {
	_, err := s.db.Exec(`UPDATE users SET password_hash=? WHERE id=?`, passwordHash, userID)
	return err
}

func (s *Store) UpsertBootstrapAdmin(username, passwordHash string) error {
	has, err := s.HasUsers()
	if err != nil {
		return err
	}
	if has {
		return nil
	}
	_, err = s.CreateUser(username, passwordHash, "admin")
	return err
}

func (s *Store) CreateSession(tokenHash string, userID int64, csrf string, ttl time.Duration) error {
	now := time.Now().Unix()
	exp := now + int64(ttl.Seconds())
	_, err := s.db.Exec(`INSERT INTO sessions(token_hash, user_id, csrf_token, created_at, expires_at) VALUES(?,?,?,?,?)`,
		tokenHash, userID, csrf, now, exp)
	return err
}

func (s *Store) GetSession(tokenHash string) (*Session, error) {
	now := time.Now().Unix()
	var sess Session
	err := s.db.QueryRow(`
		SELECT s.token_hash, s.user_id, u.username, u.role, s.csrf_token, s.created_at, s.expires_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash=? AND s.expires_at>?`, tokenHash, now).
		Scan(&sess.TokenHash, &sess.UserID, &sess.Username, &sess.Role, &sess.CSRFToken, &sess.CreatedAt, &sess.ExpiresAt)
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash=?`, tokenHash)
	return err
}

func (s *Store) DeleteUserSessions(userID int64) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE user_id=?`, userID)
	return err
}

func (s *Store) PruneExpired() error {
	now := time.Now().Unix()
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, now)
	_, _ = s.db.Exec(`DELETE FROM shares WHERE expires_at IS NOT NULL AND expires_at <= ?`, now)
	// Keep last 2000 audit events.
	_, _ = s.db.Exec(`DELETE FROM audit_log WHERE id NOT IN (SELECT id FROM audit_log ORDER BY id DESC LIMIT 2000)`)
	return nil
}

func (s *Store) CreateToken(t *APIToken) error {
	now := time.Now().Unix()
	t.CreatedAt = now
	res, err := s.db.Exec(`
		INSERT INTO api_tokens(name, token_hash, prefix_hint, scope_path, can_read, can_write, can_delete, expires_at, created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		t.Name, t.TokenHash, t.PrefixHint, t.ScopePath, boolToInt(t.CanRead), boolToInt(t.CanWrite), boolToInt(t.CanDelete), t.ExpiresAt, now)
	if err != nil {
		return err
	}
	t.ID, _ = res.LastInsertId()
	return nil
}

func (s *Store) LookupToken(tokenHash string) (*APIToken, error) {
	now := time.Now().Unix()
	var t APIToken
	var cr, cw, cd int
	var exp, last sql.NullInt64
	err := s.db.QueryRow(`
		SELECT id, name, token_hash, prefix_hint, scope_path, can_read, can_write, can_delete, expires_at, last_used_at, created_at
		FROM api_tokens WHERE token_hash=?`, tokenHash).
		Scan(&t.ID, &t.Name, &t.TokenHash, &t.PrefixHint, &t.ScopePath, &cr, &cw, &cd, &exp, &last, &t.CreatedAt)
	if err != nil {
		return nil, err
	}
	if exp.Valid && exp.Int64 <= now {
		return nil, sql.ErrNoRows
	}
	t.CanRead = cr == 1
	t.CanWrite = cw == 1
	t.CanDelete = cd == 1
	if exp.Valid {
		v := exp.Int64
		t.ExpiresAt = &v
	}
	if last.Valid {
		v := last.Int64
		t.LastUsedAt = &v
	}
	_, _ = s.db.Exec(`UPDATE api_tokens SET last_used_at=? WHERE id=?`, now, t.ID)
	return &t, nil
}

func (s *Store) ListTokens() ([]APIToken, error) {
	rows, err := s.db.Query(`
		SELECT id, name, prefix_hint, scope_path, can_read, can_write, can_delete, expires_at, last_used_at, created_at
		FROM api_tokens ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		var t APIToken
		var cr, cw, cd int
		var exp, last sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Name, &t.PrefixHint, &t.ScopePath, &cr, &cw, &cd, &exp, &last, &t.CreatedAt); err != nil {
			return nil, err
		}
		t.CanRead = cr == 1
		t.CanWrite = cw == 1
		t.CanDelete = cd == 1
		if exp.Valid {
			v := exp.Int64
			t.ExpiresAt = &v
		}
		if last.Valid {
			v := last.Int64
			t.LastUsedAt = &v
		}
		out = append(out, t)
	}
	if out == nil {
		out = []APIToken{}
	}
	return out, rows.Err()
}

func (s *Store) DeleteToken(id int64) error {
	res, err := s.db.Exec(`DELETE FROM api_tokens WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errors.New("token not found")
	}
	return nil
}

func (s *Store) CreateShare(sh *Share) error {
	now := time.Now().Unix()
	sh.CreatedAt = now
	sh.HasPassword = sh.PasswordHash != ""
	res, err := s.db.Exec(`
		INSERT INTO shares(token_hash, token, path, is_dir, password_hash, allow_upload, downloads, max_downloads, expires_at, created_at, note)
		VALUES(?,?,?,?,?,?,0,?,?,?,?)`,
		sh.TokenHash, sh.Token, sh.Path, boolToInt(sh.IsDir), sh.PasswordHash, boolToInt(sh.AllowUpload), sh.MaxDownloads, sh.ExpiresAt, now, sh.Note)
	if err != nil {
		return err
	}
	sh.ID, _ = res.LastInsertId()
	return nil
}

func (s *Store) GetShareByHash(tokenHash string) (*Share, error) {
	now := time.Now().Unix()
	var sh Share
	var isDir, allowUp int
	var exp sql.NullInt64
	err := s.db.QueryRow(`
		SELECT id, token_hash, token, path, is_dir, password_hash, allow_upload, downloads, max_downloads, expires_at, created_at, note
		FROM shares WHERE token_hash=?`, tokenHash).
		Scan(&sh.ID, &sh.TokenHash, &sh.Token, &sh.Path, &isDir, &sh.PasswordHash, &allowUp, &sh.Downloads, &sh.MaxDownloads, &exp, &sh.CreatedAt, &sh.Note)
	if err != nil {
		return nil, err
	}
	if exp.Valid && exp.Int64 <= now {
		return nil, sql.ErrNoRows
	}
	sh.IsDir = isDir == 1
	sh.AllowUpload = allowUp == 1
	sh.HasPassword = sh.PasswordHash != ""
	if exp.Valid {
		v := exp.Int64
		sh.ExpiresAt = &v
	}
	return &sh, nil
}

func (s *Store) IncrementShareDownload(id int64) error {
	_, err := s.db.Exec(`UPDATE shares SET downloads = downloads + 1 WHERE id=?`, id)
	return err
}

func (s *Store) ListShares() ([]Share, error) {
	rows, err := s.db.Query(`
		SELECT id, token, path, is_dir, password_hash, allow_upload, downloads, max_downloads, expires_at, created_at, note
		FROM shares ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Share
	for rows.Next() {
		var sh Share
		var isDir, allowUp int
		var exp sql.NullInt64
		if err := rows.Scan(&sh.ID, &sh.Token, &sh.Path, &isDir, &sh.PasswordHash, &allowUp, &sh.Downloads, &sh.MaxDownloads, &exp, &sh.CreatedAt, &sh.Note); err != nil {
			return nil, err
		}
		sh.IsDir = isDir == 1
		sh.AllowUpload = allowUp == 1
		sh.HasPassword = sh.PasswordHash != ""
		sh.PasswordHash = ""
		if exp.Valid {
			v := exp.Int64
			sh.ExpiresAt = &v
		}
		out = append(out, sh)
	}
	if out == nil {
		out = []Share{}
	}
	return out, rows.Err()
}

func (s *Store) DeleteShare(id int64) error {
	res, err := s.db.Exec(`DELETE FROM shares WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errors.New("share not found")
	}
	return nil
}

func (s *Store) CreateUpload(u *Upload) error {
	now := time.Now().Unix()
	u.CreatedAt = now
	u.UpdatedAt = now
	_, err := s.db.Exec(`
		INSERT INTO uploads(id, target_path, temp_path, total_size, offset, sha256, overwrite, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		u.ID, u.TargetPath, u.TempPath, u.TotalSize, u.Offset, u.SHA256, boolToInt(u.Overwrite), now, now)
	return err
}

func (s *Store) GetUpload(id string) (*Upload, error) {
	var u Upload
	var ov int
	err := s.db.QueryRow(`
		SELECT id, target_path, temp_path, total_size, offset, sha256, overwrite, created_at, updated_at
		FROM uploads WHERE id=?`, id).
		Scan(&u.ID, &u.TargetPath, &u.TempPath, &u.TotalSize, &u.Offset, &u.SHA256, &ov, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return nil, err
	}
	u.Overwrite = ov == 1
	return &u, nil
}

func (s *Store) UpdateUploadOffset(id string, offset int64) error {
	_, err := s.db.Exec(`UPDATE uploads SET offset=?, updated_at=? WHERE id=?`, offset, time.Now().Unix(), id)
	return err
}

func (s *Store) DeleteUpload(id string) error {
	_, err := s.db.Exec(`DELETE FROM uploads WHERE id=?`, id)
	return err
}

func (s *Store) PruneStaleUploads(olderThan time.Duration) ([]string, error) {
	cutoff := time.Now().Add(-olderThan).Unix()
	rows, err := s.db.Query(`SELECT id, temp_path FROM uploads WHERE updated_at < ?`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type item struct {
		id, tmp string
	}
	var stale []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.tmp); err == nil {
			stale = append(stale, it)
		}
	}
	var removed []string
	for _, it := range stale {
		_ = os.Remove(it.tmp)
		_, _ = s.db.Exec(`DELETE FROM uploads WHERE id=?`, it.id)
		removed = append(removed, it.id)
	}
	return removed, nil
}

func (s *Store) LogAudit(actor, action, path, ip string) {
	_, _ = s.db.Exec(`INSERT INTO audit_log(actor, action, path, ip, created_at) VALUES(?,?,?,?,?)`,
		actor, action, path, ip, time.Now().Unix())
}

func (s *Store) ListAudit(limit int) ([]AuditEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT id, actor, action, path, ip, created_at FROM audit_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEvent
	for rows.Next() {
		var a AuditEvent
		if err := rows.Scan(&a.ID, &a.Actor, &a.Action, &a.Path, &a.IP, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if out == nil {
		out = []AuditEvent{}
	}
	return out, rows.Err()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
