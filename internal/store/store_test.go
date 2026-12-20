package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cairophp/cli/internal/attest"
	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/release"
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

// A download has the runtime's path only after its attestation was asked
// for, and can run from the moment it has it: a file found at that path is
// taken for the runtime by its sum, so one left there by a run that was
// stopped in the middle must be whole, checked and executable.
func TestADownloadHasItsPathOnceItWasChecked(t *testing.T) {
	t.Setenv("CAIRO_HOME", t.TempDir())
	home, _ := Home()
	runtime := []byte("the runtime")
	sum := sha256.Sum256(runtime)
	l := &lock.Lock{Cairo: "v0.18.0", PHP: "8.6", Assets: map[string]lock.Asset{
		Platform(): {Name: "cairo-php8.6-" + Platform(), SHA256: hex.EncodeToString(sum[:])},
	}}
	path := Path(home, l.Cairo, l.PHP)
	early := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/"+l.Assets[Platform()].Name):
			w.Write(runtime)
		case strings.HasSuffix(r.URL.Path, "/"+attest.Bundle) || strings.Contains(r.URL.Path, "/attestations/"):
			if _, err := os.Stat(path); err == nil {
				early = true
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	gh := &release.Client{API: srv.URL, Download: srv.URL, HTTP: srv.Client()}
	got, err := Ensure(context.Background(), gh, &attest.Checker{GitHub: gh, Warn: io.Discard}, l, io.Discard)
	if err != nil || got != path {
		t.Fatalf("got %q, %v", got, err)
	}
	if early {
		t.Error("the download had the runtime's path before its attestation was asked for")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("the runtime: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*")); len(left) != 1 {
		t.Errorf("the store has %v", left)
	}

	// A release that is attested and shows no attestation: nothing is kept.
	l.Cairo = "v0.19.0"
	path = Path(home, l.Cairo, l.PHP)
	if _, err := Ensure(context.Background(), gh, &attest.Checker{GitHub: gh, Warn: io.Discard}, l, io.Discard); err == nil {
		t.Fatal("a runtime with no attestation was installed")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*")); len(left) != 0 {
		t.Errorf("a refused download left %v", left)
	}
}
