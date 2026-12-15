package store

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	fcrypto "github.com/kacperkwapisz/mainspring/internal/crypto"
)

// ImageStore keeps the pictures the MCP image tool makes, as files named
// <id>.<ext> in one folder next to the database. With no folder (an in-memory
// database: the demo, tests) it keeps them in memory.
type ImageStore struct {
	dir string
	mu  sync.Mutex
	mem map[string]memImage
}

type memImage struct {
	raw     []byte
	created time.Time
}

// ErrNoImage is returned for a name that isn't a stored picture.
var ErrNoImage = errors.New("no such image")

// imageTypes are the picture formats kept, by extension.
var imageTypes = map[string]string{"png": "image/png", "jpeg": "image/jpeg", "webp": "image/webp"}

func NewImageStore(dir string) *ImageStore {
	return &ImageStore{dir: dir, mem: map[string]memImage{}}
}

// Save stores a picture and returns its file name. The format comes from the
// bytes; anything that isn't PNG, JPEG or WebP is refused.
func (s *ImageStore) Save(raw []byte) (string, error) {
	ext := ""
	for e, ct := range imageTypes {
		if http.DetectContentType(raw) == ct {
			ext = e
		}
	}
	if ext == "" {
		return "", errors.New("the picture isn't PNG, JPEG or WebP")
	}
	name := fcrypto.RandomID(16) + "." + ext
	if s.dir == "" {
		s.mu.Lock()
		s.mem[name] = memImage{raw: raw, created: time.Now()}
		s.mu.Unlock()
		return name, nil
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	tmp := filepath.Join(s.dir, "."+name)
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return "", err
	}
	return name, os.Rename(tmp, filepath.Join(s.dir, name))
}

// Open reads a stored picture and its content type.
func (s *ImageStore) Open(name string) ([]byte, string, error) {
	ct, ok := imageNameType(name)
	if !ok {
		return nil, "", ErrNoImage
	}
	if s.dir == "" {
		s.mu.Lock()
		img, found := s.mem[name]
		s.mu.Unlock()
		if !found {
			return nil, "", ErrNoImage
		}
		return img.raw, ct, nil
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", ErrNoImage
	}
	return raw, ct, err
}

// Purge deletes pictures older than maxAge and returns how many went.
func (s *ImageStore) Purge(maxAge time.Duration) (int, error) {
	cutoff := time.Now().Add(-maxAge)
	n := 0
	if s.dir == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		for name, img := range s.mem {
			if img.created.Before(cutoff) {
				delete(s.mem, name)
				n++
			}
		}
		return n, nil
	}
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || e.IsDir() || !info.ModTime().Before(cutoff) {
			continue
		}
		if os.Remove(filepath.Join(s.dir, e.Name())) == nil {
			n++
		}
	}
	return n, nil
}

// ValidImageName reports whether name has the shape Save gives.
func ValidImageName(name string) bool {
	_, ok := imageNameType(name)
	return ok
}

// imageNameType checks a name has the shape Save gives (a random ID and a
// known extension, nothing that could leave the folder) and returns its type.
func imageNameType(name string) (string, bool) {
	id, ext, ok := strings.Cut(name, ".")
	if !ok || len(id) < 16 || len(id) > 64 {
		return "", false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return "", false
		}
	}
	ct, known := imageTypes[ext]
	return ct, known
}
