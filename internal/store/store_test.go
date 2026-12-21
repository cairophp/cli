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
	l := &lock.Lock{Cairo: "v0.19.0", PHP: "8.6", Assets: map[string]lock.Asset{
		Platform(): {Name: "cairo-php8.6-" + Platform(), SHA256: hex.EncodeToString(sum[:])},
	}}
	path := Path(home, l.Cairo, l.PHP)
	k := unattested(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(b []byte) {
		if err := os.WriteFile(path, b, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	write([]byte("another file"))
	if _, err := Ensure(context.Background(), k.GitHub, k, l, io.Discard); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("a file that is not the lock's: %v", err)
	}
	write(good)
	if _, err := Ensure(context.Background(), k.GitHub, k, l, io.Discard); err != nil {
		t.Fatalf("the lock's file: %v", err)
	}
	write([]byte("changed after"))
	if _, err := Ensure(context.Background(), k.GitHub, k, l, io.Discard); err == nil {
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
	l := &lock.Lock{Cairo: "v0.19.0", PHP: "8.6", Assets: map[string]lock.Asset{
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
	got, err := Ensure(context.Background(), gh, &attest.Checker{GitHub: gh, Warn: io.Discard, Mode: attest.Never}, l, io.Discard)
	if err != nil || got != path {
		t.Fatalf("got %q, %v", got, err)
	}
	if early {
		t.Error("the download had the runtime's path before its attestation was asked for")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("the runtime: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*")); len(left) != 2 { // and its marker
		t.Errorf("the store has %v", left)
	}

	// A release that is attested and shows no attestation: nothing is kept.
	l.Cairo = "v0.20.0"
	path = Path(home, l.Cairo, l.PHP)
	if _, err := Ensure(context.Background(), gh, &attest.Checker{GitHub: gh, Warn: io.Discard}, l, io.Discard); err == nil {
		t.Fatal("a runtime with no attestation was installed")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*")); len(left) != 0 {
		t.Errorf("a refused download left %v", left)
	}
}

// unattested is a checker of a GitHub that has no attestation, which takes
// what it cannot check (CAIRO_REQUIRE_ATTESTATION=0).
func unattested(t *testing.T) *attest.Checker {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	gh := &release.Client{API: srv.URL, Download: srv.URL, HTTP: srv.Client()}
	return &attest.Checker{GitHub: gh, Warn: io.Discard, Mode: attest.Never}
}

// A file in the store that no attestation vouched for (a download of CLI
// 0.1.1, or one with CAIRO_REQUIRE_ATTESTATION=0) has its attestation asked
// for again at each use, until one is required and refuses it.
func TestAFileTakenUnattestedIsCheckedAgain(t *testing.T) {
	t.Setenv("CAIRO_HOME", t.TempDir())
	home, _ := Home()
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/"+attest.Bundle) {
			asked++
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	gh := &release.Client{API: srv.URL, Download: srv.URL, HTTP: srv.Client()}
	k := &attest.Checker{GitHub: gh, Warn: io.Discard, Mode: attest.Never}
	path := filepath.Join(home, "skills", "v0.19.0", "cairo-skills.tar.gz")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte("skills"), 0o644)
	sum := sha256.Sum256([]byte("skills"))
	for range 2 {
		if err := CheckOnce(context.Background(), k, "v0.19.0", "cairo-skills.tar.gz", path, hex.EncodeToString(sum[:])); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 2 {
		t.Errorf("its attestation was asked for %d times in two uses; want each time", asked)
	}
	k.Mode = attest.ByRelease
	err := CheckOnce(context.Background(), k, "v0.19.0", "cairo-skills.tar.gz", path, hex.EncodeToString(sum[:]))
	if err == nil || !strings.Contains(err.Error(), "remove "+path) {
		t.Errorf("required: %v", err)
	}
}

// A file that an attestation vouched for is not checked again until it
// changes: its marker says it was attested.
func TestAFileVouchedForIsCheckedOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	os.WriteFile(path, []byte("x"), 0o644)
	sum := sha256.Sum256([]byte("x"))
	if err := mark(path, hex.EncodeToString(sum[:]), true); err != nil {
		t.Fatal(err)
	}
	if err := CheckOnce(context.Background(), nil, "v0.19.0", "f", path, hex.EncodeToString(sum[:])); err != nil {
		t.Errorf("a file vouched for was checked again: %v", err)
	}
	os.WriteFile(path, []byte("y"), 0o644)
	if err := CheckOnce(context.Background(), unattested(t), "v0.19.0", "f", path, hex.EncodeToString(sum[:])); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("a file that changed: %v", err)
	}
}

// An image of a release is checked the first time the machine runs it, and
// remembered once an attestation (or the pin of 0.18.0) vouched for it.
func TestAnImageIsCheckedOnce(t *testing.T) {
	t.Setenv("CAIRO_HOME", t.TempDir())
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		http.NotFound(w, r)
	}))
	defer srv.Close()
	gh := &release.Client{API: srv.URL, Download: srv.URL, HTTP: srv.Client()}
	k := &attest.Checker{GitHub: gh, Warn: io.Discard}
	pinned := "ghcr.io/cairophp/cairo:0.18.0-php8.4@sha256:237119e38368fea972a4a4d53458999e0b0ad809fca75c4ce14457f2c2f65980"
	for range 2 {
		if err := ImageOnce(context.Background(), k, "v0.18.0", pinned); err != nil {
			t.Fatal(err)
		}
	}
	other := "ghcr.io/cairophp/cairo:0.19.0-php8.4@sha256:" + strings.Repeat("ab", 32)
	for range 2 {
		if err := ImageOnce(context.Background(), k, "v0.19.0", other); err == nil || !strings.Contains(err.Error(), "needs GitHub and Sigstore once") {
			t.Fatalf("an image with no attestation: %v", err)
		}
	}
	if asked == 0 {
		t.Error("the image of 0.19.0 was not checked")
	}
	k.Mode = attest.Never
	asked = 0
	for range 2 {
		if err := ImageOnce(context.Background(), k, "v0.19.0", other); err != nil {
			t.Fatal(err)
		}
	}
	if asked < 2 {
		t.Error("an image taken unattested was remembered")
	}
}
