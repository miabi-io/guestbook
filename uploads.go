package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/google/uuid"
)

var photoExts = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

var photoName = regexp.MustCompile(`^[0-9a-f-]{36}\.(jpg|png|gif|webp)$`)

var errPhotoType = errors.New("the photo must be a JPEG, PNG, GIF or WebP image")

// Uploads stores entry photos as files, so they live on the /data volume next to the SQLite database.
type Uploads struct {
	dir      string
	maxBytes int64
}

func NewUploads(dir string, maxMB int) (*Uploads, error) {
	if maxMB <= 0 {
		maxMB = 5
	}
	if err := os.MkdirAll(dir, 0o775); err != nil {
		return nil, fmt.Errorf("create uploads directory %s: %w", dir, err)
	}
	return &Uploads{dir: dir, maxBytes: int64(maxMB) << 20}, nil
}

func (u *Uploads) MaxBytes() int64 { return u.maxBytes }

// Save sniffs the content rather than trusting the client's Content-Type, then writes the file under a random name.
func (u *Uploads) Save(r io.Reader) (string, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", errPhotoType
	}
	ext, ok := photoExts[http.DetectContentType(head[:n])]
	if !ok {
		return "", errPhotoType
	}

	tmp, err := os.CreateTemp(u.dir, ".upload-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	written, err := io.Copy(tmp, io.LimitReader(io.MultiReader(bytes.NewReader(head[:n]), r), u.maxBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if written > u.maxBytes {
		return "", fmt.Errorf("the photo is larger than %d MB", u.maxBytes>>20)
	}
	name := uuid.NewString() + ext
	if err := os.Rename(tmp.Name(), filepath.Join(u.dir, name)); err != nil {
		return "", err
	}
	return name, nil
}

// Path returns the file for name, or "" when name could escape the directory.
func (u *Uploads) Path(name string) string {
	if !photoName.MatchString(name) {
		return ""
	}
	return filepath.Join(u.dir, name)
}

// Sweep deletes photos no entry references; minAge spares uploads whose entry is still being saved.
func (u *Uploads) Sweep(ctx context.Context, store *Store, minAge time.Duration, dryRun bool) (int, error) {
	keep, err := store.PhotoNames(ctx)
	if err != nil {
		return 0, err
	}
	files, err := os.ReadDir(u.dir)
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(-minAge)
	removed := 0
	for _, f := range files {
		if f.IsDir() || !photoName.MatchString(f.Name()) || keep[f.Name()] {
			continue
		}
		info, err := f.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if !dryRun {
			if err := os.Remove(filepath.Join(u.dir, f.Name())); err != nil {
				return removed, err
			}
		}
		removed++
	}
	return removed, nil
}
