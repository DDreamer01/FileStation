package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

var (
	ErrInvalidPath = errors.New("invalid path")
	ErrDotfile     = errors.New("access to hidden dotfiles is disabled")
	ErrIsDir       = errors.New("target is a directory")
)

var extMIME = map[string]string{
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".mov":  "video/quicktime",
	".webm": "video/webm",
	".mkv":  "video/x-matroska",
	".avi":  "video/x-msvideo",
	".wmv":  "video/x-ms-wmv",
	".flv":  "video/x-flv",
	".ts":   "video/mp2t",
	".m2ts": "video/mp2t",
	".mts":  "video/mp2t",
	".mpeg": "video/mpeg",
	".mpg":  "video/mpeg",
	".3gp":  "video/3gpp",
	".3g2":  "video/3gpp2",
	".ogv":  "video/ogg",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".ogg":  "audio/ogg",
	".oga":  "audio/ogg",
	".opus": "audio/opus",
	".flac": "audio/flac",
	".wav":  "audio/wav",
	".weba": "audio/webm",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".ico":  "image/x-icon",
	".bmp":  "image/bmp",
	".tiff": "image/tiff",
	".tif":  "image/tiff",
	".avif": "image/avif",
	".txt":  "text/plain; charset=utf-8",
	".md":   "text/markdown; charset=utf-8",
	".csv":  "text/csv; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".htm":  "text/html; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".mjs":  "text/javascript; charset=utf-8",
	".json": "application/json; charset=utf-8",
	".xml":  "application/xml; charset=utf-8",
	".yaml": "text/yaml; charset=utf-8",
	".yml":  "text/yaml; charset=utf-8",
	".toml": "application/toml; charset=utf-8",
	".py":   "text/x-python; charset=utf-8",
	".sh":   "text/x-sh; charset=utf-8",
	".go":   "text/plain; charset=utf-8",
	".rs":   "text/plain; charset=utf-8",
	".ts.":  "text/plain; charset=utf-8",
	".ini":  "text/plain; charset=utf-8",
	".conf": "text/plain; charset=utf-8",
	".log":  "text/plain; charset=utf-8",
	".sql":  "text/plain; charset=utf-8",
	".pdf":  "application/pdf",
	".zip":  "application/zip",
	".tar":  "application/x-tar",
	".gz":   "application/gzip",
	".bz2":  "application/x-bzip2",
	".xz":   "application/x-xz",
	".7z":   "application/x-7z-compressed",
	".rar":  "application/vnd.rar",
}

func MimeType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if m, ok := extMIME[ext]; ok {
		return m
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return m
	}
	return "application/octet-stream"
}

func Category(name string, isDir bool) string {
	if isDir {
		return "dir"
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".mp4", ".m4v", ".webm", ".mov", ".mkv", ".avi", ".ogv", ".m2ts", ".mts", ".flv", ".wmv", ".mpeg", ".mpg", ".3gp", ".3g2":
		return "video"
	case ".mp3", ".m4a", ".aac", ".ogg", ".oga", ".opus", ".flac", ".wav", ".weba":
		return "audio"
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".svg", ".bmp", ".ico", ".tiff", ".tif", ".avif":
		return "image"
	case ".pdf":
		return "pdf"
	case ".zip", ".tar", ".gz", ".bz2", ".xz", ".7z", ".rar":
		return "archive"
	case ".txt", ".md", ".csv", ".html", ".htm", ".css", ".js", ".mjs", ".ts", ".tsx", ".jsx", ".json", ".xml", ".yaml", ".yml", ".py", ".sh", ".toml", ".ini", ".conf", ".log", ".rs", ".go", ".java", ".c", ".cpp", ".h", ".rb", ".php", ".swift", ".kt", ".dart", ".vue", ".sql":
		return "text"
	default:
		return "file"
	}
}

func IsActiveContent(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".html", ".htm", ".xhtml", ".svg", ".svgz", ".xml", ".xsl":
		return true
	default:
		return false
	}
}

// CleanVirtualPath normalizes a user-supplied URL/API path to a canonical POSIX path starting with "/".
func CleanVirtualPath(p string) (string, error) {
	if strings.ContainsRune(p, 0) {
		return "", ErrInvalidPath
	}
	p = strings.ReplaceAll(p, "\\", "/")
	cleaned := path.Clean("/" + p)
	if !strings.HasPrefix(cleaned, "/") {
		return "", ErrInvalidPath
	}
	return cleaned, nil
}

func HasDotSegment(virtualPath string) bool {
	for _, seg := range strings.Split(virtualPath, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

// ResolveSafe maps a virtual path into baseDir (already realpath'd), rejecting traversal and escaping symlinks.
// It handles non-existent targets (e.g. for PUT/mkdir) by resolving the nearest existing ancestor.
func ResolveSafe(baseDir, virtualPath string, allowDotfiles bool) (absPath string, cleanVPath string, err error) {
	cleanVPath, err = CleanVirtualPath(virtualPath)
	if err != nil {
		return "", "", err
	}
	if !allowDotfiles && HasDotSegment(cleanVPath) {
		return "", "", ErrDotfile
	}
	rel := strings.TrimPrefix(cleanVPath, "/")
	candidate := filepath.Join(baseDir, filepath.FromSlash(rel))

	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return "", "", err
	}

	resolved, err := resolveWithMissing(candidate)
	if err != nil {
		return "", "", ErrInvalidPath
	}
	if resolved != realBase && !strings.HasPrefix(resolved, realBase+string(os.PathSeparator)) {
		return "", "", ErrInvalidPath
	}
	return resolved, cleanVPath, nil
}

func resolveWithMissing(candidate string) (string, error) {
	if real, err := filepath.EvalSymlinks(candidate); err == nil {
		return real, nil
	}
	// Walk upward until an existing ancestor resolves via EvalSymlinks, then re-append missing parts.
	var missing []string
	cur := filepath.Clean(candidate)
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", ErrInvalidPath
		}
		missing = append([]string{filepath.Base(cur)}, missing...)
		cur = parent
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			out := real
			for _, m := range missing {
				if m == "." || m == ".." {
					return "", ErrInvalidPath
				}
				out = filepath.Join(out, m)
			}
			return out, nil
		}
	}
}

// IsContainedSymlink checks whether an existing entry inside baseDir stays inside baseDir when followed.
func IsContained(baseDir, fullPath string) bool {
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return false
	}
	realPath, err := filepath.EvalSymlinks(fullPath)
	if err != nil {
		return false
	}
	return realPath == realBase || strings.HasPrefix(realPath, realBase+string(os.PathSeparator))
}

func PrefixAllowed(vpath, scopePrefix string) bool {
	p, err := CleanVirtualPath(vpath)
	if err != nil {
		return false
	}
	s, err := CleanVirtualPath(scopePrefix)
	if err != nil {
		return false
	}
	if s == "/" {
		return true
	}
	return p == s || strings.HasPrefix(p, s+"/")
}

type DiskInfo struct {
	Total uint64  `json:"total"`
	Used  uint64  `json:"used"`
	Free  uint64  `json:"free"`
	Pct   float64 `json:"pct"`
}

func GetDiskInfo(dir string) DiskInfo {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return DiskInfo{}
	}
	total := st.Blocks * uint64(st.Bsize)
	free := st.Bavail * uint64(st.Bsize)
	var used uint64
	if total >= free {
		used = total - free
	}
	pct := 0.0
	if total > 0 {
		pct = float64(used) / float64(total) * 100.0
		// Round to 1 decimal.
		pct = float64(int(pct*10+0.5)) / 10.0
	}
	return DiskInfo{Total: total, Used: used, Free: free, Pct: pct}
}

func HumanSize(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

// AtomicWriteStream writes r into a temporary file in the target directory, fsyncs, and atomically renames to dstPath.
func AtomicWriteStream(dstPath string, r io.Reader, maxBytes int64) (written int64, err error) {
	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(dir, ".fs-tmp-*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		_ = tmp.Close()
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	var src io.Reader = r
	if maxBytes > 0 {
		src = io.LimitReader(r, maxBytes+1)
	}
	buf := make([]byte, 256*1024)
	written, err = io.CopyBuffer(tmp, src, buf)
	if err != nil {
		return written, err
	}
	if maxBytes > 0 && written > maxBytes {
		return written, errors.New("file exceeds max upload size")
	}
	if err := tmp.Chmod(0o644); err != nil {
		return written, err
	}
	if err := tmp.Sync(); err != nil {
		return written, err
	}
	if err := tmp.Close(); err != nil {
		return written, err
	}
	if err := os.Rename(tmpName, dstPath); err != nil {
		return written, err
	}
	cleanup = false
	return written, nil
}

// CopyFileOrDir recursively copies src to dst within safe boundaries.
func CopyFileOrDir(baseDir, src, dst string, allowDotfiles bool) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return ErrInvalidPath
	}
	if info.IsDir() {
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !allowDotfiles && strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if err := CopyFileOrDir(baseDir, filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), allowDotfiles); err != nil {
				return err
			}
		}
		return nil
	}
	if !IsContained(baseDir, src) {
		return ErrInvalidPath
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	_, err = AtomicWriteStream(dst, in, 0)
	return err
}

func RandomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
