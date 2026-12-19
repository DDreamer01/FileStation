package thumbs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/filestation-v2/filestation/internal/fsutil"
)

var (
	ErrUnsupported = errors.New("thumbnail not supported for file type")
	ErrNoFFmpeg    = errors.New("ffmpeg not available")
)

type Service struct {
	cacheDir   string
	ffmpegPath string
	maxBytes   int64
	sem        chan struct{}

	mu       sync.Mutex
	inflight map[string]*call
	failedAt map[string]time.Time
}

type call struct {
	done chan struct{}
	path string
	err  error
}

func New(stateDir, ffmpegPath string, workers int, maxMB int64) (*Service, error) {
	cacheDir := filepath.Join(stateDir, "thumbs")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return nil, err
	}
	if ffmpegPath == "" {
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			ffmpegPath = p
		}
	}
	if workers < 1 {
		workers = 2
	}
	if maxMB <= 0 {
		maxMB = 512
	}
	return &Service{
		cacheDir:   cacheDir,
		ffmpegPath: ffmpegPath,
		maxBytes:   maxMB << 20,
		sem:        make(chan struct{}, workers),
		inflight:   make(map[string]*call),
		failedAt:   make(map[string]time.Time),
	}, nil
}

func (s *Service) HasFFmpeg() bool { return s.ffmpegPath != "" }

func (s *Service) keyFor(srcPath string, info os.FileInfo, maxDim int) string {
	raw := fmt.Sprintf("%s|%d|%d|%d", srcPath, info.Size(), info.ModTime().UnixNano(), maxDim)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

// Get returns the path to a cached JPEG thumbnail, deduplicating concurrent requests via singleflight
// and bounding CPU usage with a worker semaphore.
func (s *Service) Get(ctx context.Context, srcPath string, maxDim int) (string, error) {
	if maxDim != 640 {
		maxDim = 320
	}
	cat := fsutil.Category(srcPath, false)
	if cat != "image" && cat != "video" {
		return "", ErrUnsupported
	}
	ext := strings.ToLower(filepath.Ext(srcPath))
	if ext == ".svg" || ext == ".ico" {
		return "", ErrUnsupported
	}

	info, err := os.Stat(srcPath)
	if err != nil {
		return "", err
	}
	if cat == "video" && info.Size() < 1024 {
		return "", ErrUnsupported
	}

	key := s.keyFor(srcPath, info, maxDim)
	outPath := filepath.Join(s.cacheDir, key+".jpg")
	if _, err := os.Stat(outPath); err == nil {
		now := time.Now()
		_ = os.Chtimes(outPath, now, now)
		return outPath, nil
	}

	s.mu.Lock()
	if ts, ok := s.failedAt[key]; ok && time.Since(ts) < 5*time.Minute {
		s.mu.Unlock()
		return "", errors.New("thumbnail recently failed")
	}
	if len(s.failedAt) > 2000 {
		for k, ts := range s.failedAt {
			if time.Since(ts) >= 5*time.Minute {
				delete(s.failedAt, k)
			}
		}
	}
	if c, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		select {
		case <-c.done:
			return c.path, c.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	c := &call{done: make(chan struct{})}
	s.inflight[key] = c
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.inflight, key)
			if c.err != nil {
				s.failedAt[key] = time.Now()
			}
			s.mu.Unlock()
			close(c.done)
		}()

		s.sem <- struct{}{}
		defer func() { <-s.sem }()

		if _, err := os.Stat(outPath); err == nil {
			c.path = outPath
			return
		}
		if cat == "image" {
			err = s.generateImageThumb(srcPath, outPath, maxDim)
		} else {
			err = s.generateVideoThumb(srcPath, outPath, maxDim)
		}
		if err != nil {
			_ = os.Remove(outPath)
			c.err = err
			return
		}
		c.path = outPath
	}()

	select {
	case <-c.done:
		return c.path, c.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (s *Service) generateImageThumb(srcPath, outPath string, maxDim int) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		// Fall back to ffmpeg if available (handles avif, tiff, bmp, weird jpegs).
		if s.ffmpegPath != "" {
			return s.generateVideoThumb(srcPath, outPath, maxDim)
		}
		return err
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return errors.New("empty image dimensions")
	}

	nw, nh := fitBox(w, h, maxDim)
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)

	tmp, err := os.CreateTemp(s.cacheDir, ".thumb-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := jpeg.Encode(tmp, dst, &jpeg.Options{Quality: 82}); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	_ = tmp.Close()
	return os.Rename(tmpName, outPath)
}

func (s *Service) generateVideoThumb(srcPath, outPath string, maxDim int) error {
	if s.ffmpegPath == "" {
		return ErrNoFFmpeg
	}
	for _, ts := range []string{"00:00:01", "00:00:00"} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		tmpName := outPath + ".tmp." + fsutil.RandomHex(4) + ".jpg"
		scaleExpr := fmt.Sprintf("scale='min(%d,iw)':-2", maxDim)
		cmd := exec.CommandContext(ctx, s.ffmpegPath,
			"-hide_banner", "-loglevel", "error", "-y",
			"-ss", ts, "-i", srcPath,
			"-frames:v", "1", "-vf", scaleExpr,
			"-q:v", "4", "-f", "image2", tmpName,
		)
		err := cmd.Run()
		cancel()
		if err == nil {
			if info, statErr := os.Stat(tmpName); statErr == nil && info.Size() > 0 {
				return os.Rename(tmpName, outPath)
			}
		}
		_ = os.Remove(tmpName)
	}
	return errors.New("ffmpeg thumbnail generation failed")
}

func fitBox(w, h, maxDim int) (int, int) {
	if w <= maxDim && h <= maxDim {
		return w, h
	}
	if w >= h {
		return maxDim, max(1, h*maxDim/w)
	}
	return max(1, w*maxDim/h), maxDim
}

// Prune trims the thumbnail cache to stay under maxBytes (LRU by mtime).
func (s *Service) Prune() {
	entries, err := os.ReadDir(s.cacheDir)
	if err != nil {
		return
	}
	type item struct {
		path string
		size int64
		mod  time.Time
	}
	var items []item
	var total int64
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(s.cacheDir, e.Name())
		items = append(items, item{path: p, size: info.Size(), mod: info.ModTime()})
		total += info.Size()
	}
	if total <= s.maxBytes {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) })
	for _, it := range items {
		if total <= s.maxBytes*8/10 {
			break
		}
		if os.Remove(it.path) == nil {
			total -= it.size
		}
	}
}
