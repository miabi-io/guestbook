package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var onePixelPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

func TestUploadsSave(t *testing.T) {
	u, err := NewUploads(t.TempDir(), 1)
	if err != nil {
		t.Fatal(err)
	}
	name, err := u.Save(bytes.NewReader(onePixelPNG))
	if err != nil {
		t.Fatalf("save png: %v", err)
	}
	if filepath.Ext(name) != ".png" || u.Path(name) == "" {
		t.Fatalf("unexpected name %q", name)
	}
	if _, err := u.Save(bytes.NewReader([]byte("<html>not an image</html>"))); err != errPhotoType {
		t.Fatalf("html accepted: %v", err)
	}
	big := append(append([]byte{}, onePixelPNG...), make([]byte, 2<<20)...)
	if _, err := u.Save(bytes.NewReader(big)); err == nil {
		t.Fatal("oversized photo accepted")
	}
	for _, bad := range []string{"../guestbook.db", "x.png", "", name + "/.."} {
		if u.Path(bad) != "" {
			t.Fatalf("Path(%q) should be refused", bad)
		}
	}
}

func TestUploadsSweep(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	u, _ := NewUploads(t.TempDir(), 1)
	kept, _ := u.Save(bytes.NewReader(onePixelPNG))
	orphan, _ := u.Save(bytes.NewReader(onePixelPNG))
	fresh, _ := u.Save(bytes.NewReader(onePixelPNG))
	if _, err := s.Create(ctx, "a", "with photo", kept, "r1", ""); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, n := range []string{kept, orphan} {
		_ = os.Chtimes(u.Path(n), old, old)
	}

	n, err := u.Sweep(ctx, s, time.Hour, false)
	if err != nil || n != 1 {
		t.Fatalf("sweep removed %d (%v), want 1", n, err)
	}
	for name, want := range map[string]bool{kept: true, orphan: false, fresh: true} {
		if _, err := os.Stat(u.Path(name)); (err == nil) != want {
			t.Fatalf("%s present=%v, want %v", name, err == nil, want)
		}
	}
}

func TestPhotosAllowedUntilTurnedOff(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	st, _ := s.Settings(ctx)
	st.resolvePhotos()
	if !*st.Photos {
		t.Fatal("a wall nobody configured should allow photos")
	}
	off := false
	if err := s.SaveSettings(ctx, Settings{Photos: &off}); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Settings(ctx)
	st.resolvePhotos()
	if *st.Photos {
		t.Fatal("photos turned off by a moderator came back on")
	}
}
