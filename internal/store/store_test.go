package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cairophp/cli/internal/lock"
)

// A runtime that is in the store already is the file the lock names: it is
// checked the first time, and again once it changed.
func TestEnsureChecksARuntimeInTheStore(t *testing.T) {
	t.Setenv("CAIRO_HOME", t.TempDir())
	home, _ := Home()
	good := []byte("the runtime")
	sum := sha256.Sum256(good)
	l := &lock.Lock{Cairo: "v0.18.0", PHP: "8.6", Assets: map[string]lock.Asset{
		Platform(): {Name: "cairo-php8.6-" + Platform(), SHA256: hex.EncodeToString(sum[:])},
	}}
	path := Path(home, l.Cairo, l.PHP)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(b []byte) {
		if err := os.WriteFile(path, b, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	write([]byte("another file"))
	if _, err := Ensure(context.Background(), nil, nil, l, io.Discard); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("a file that is not the lock's: %v", err)
	}
	write(good)
	if _, err := Ensure(context.Background(), nil, nil, l, io.Discard); err != nil {
		t.Fatalf("the lock's file: %v", err)
	}
	write([]byte("changed after"))
	if _, err := Ensure(context.Background(), nil, nil, l, io.Discard); err == nil {
		t.Fatal("a file that changed after it was checked was used")
	}
}

func TestCheckSum(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("x"))
	if err := CheckSum(path, strings.ToUpper(hex.EncodeToString(sum[:]))); err != nil {
		t.Fatal(err)
	}
	if err := CheckSum(path, hex.EncodeToString(make([]byte, 32))); err == nil {
		t.Fatal("a wrong sum was accepted")
	}
}
