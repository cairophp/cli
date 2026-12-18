package attest

import (
	"bytes"
	"context"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/root"

	"github.com/cairophp/cli/internal/release"
)

// The recorded attestation is of sigstore-js 2.0.0's package, by its
// SHA-512, made by sigstore/sigstore-js's release.yml on main.
const recordedSHA512 = "46d4e2f74c4877316640000a6fdf8a8b59f1e0847667973e9859f774dd31b8f1e0937813b777fb66a2ac67d50540fe34640966eee9fc2ccca387082b4c85cd3c"

func recorded(t *testing.T) (root.TrustedMaterial, []byte) {
	t.Helper()
	material, err := root.NewTrustedRootFromPath(filepath.Join("testdata", "trusted-root.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join("testdata", "provenance.sigstore.json"))
	if err != nil {
		t.Fatal(err)
	}
	return material, b
}

func TestAGoodBundlePasses(t *testing.T) {
	material, b := recorded(t)
	digest, _ := hex.DecodeString(recordedSHA512)
	if err := Verify(material, b, Identity("sigstore/sigstore-js", "v2.0.0", ReleaseWorkflow), "sha512", digest); err != nil {
		t.Fatal(err)
	}
}

func TestABundleForAnotherFileIsRefused(t *testing.T) {
	material, b := recorded(t)
	digest, _ := hex.DecodeString(recordedSHA512)
	digest[0] ^= 1
	if err := Verify(material, b, Identity("sigstore/sigstore-js", "v2.0.0", ReleaseWorkflow), "sha512", digest); err == nil {
		t.Fatal("a bundle of another file vouched for this one")
	}
}

func TestAnotherWorkflowIsRefused(t *testing.T) {
	material, b := recorded(t)
	digest, _ := hex.DecodeString(recordedSHA512)
	for _, id := range []struct{ repo, workflow string }{
		{"cairophp/cairo", ReleaseWorkflow},        // another repository
		{"sigstore/sigstore-js", ImageWorkflow},    // another workflow of it
		{"sigstore/sigstore-js.", ReleaseWorkflow}, // a name that is no pattern
	} {
		if err := Verify(material, b, Identity(id.repo, "v2.0.0", id.workflow), "sha512", digest); err == nil {
			t.Errorf("%s %s vouched for sigstore-js's release.yml", id.repo, id.workflow)
		}
	}
	// A bundle that is none.
	if err := Verify(material, []byte(`{"mediaType":"x"}`), Identity("sigstore/sigstore-js", "v2.0.0", ReleaseWorkflow), "sha512", digest); err == nil {
		t.Error("no bundle vouched")
	}
}

// What GitHub serves the checker: the release's bundle and the API's.
func checker(t *testing.T, serve http.HandlerFunc) (*Checker, *bytes.Buffer, string) {
	t.Helper()
	srv := httptest.NewServer(serve)
	t.Cleanup(srv.Close)
	material, _ := recorded(t)
	var warn bytes.Buffer
	k := &Checker{GitHub: &release.Client{API: srv.URL, Download: srv.URL, HTTP: srv.Client()}, Warn: &warn}
	k.once.Do(func() {})
	k.material = material
	path := filepath.Join(t.TempDir(), "cairo-linux-amd64")
	if err := os.WriteFile(path, []byte("a runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	return k, &warn, path
}

func TestARefusedBundleIsRefusedEvenUnrequired(t *testing.T) {
	_, b := recorded(t)
	k, _, path := checker(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/"+Bundle) {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	})
	err := k.File(context.Background(), release.Runtime, "v0.19.0", "cairo-linux-amd64", path)
	if err == nil || !strings.Contains(err.Error(), "not vouched for") {
		t.Fatalf("got %v", err)
	}
}

func TestTheAPIsBundleIsAskedForWhereTheReleaseHasNone(t *testing.T) {
	_, b := recorded(t)
	asked := false
	k, _, path := checker(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/cairophp/cairo/attestations/sha256:") {
			asked = true
			w.Write([]byte(`{"attestations":[{"bundle":` + string(b) + `}]}`))
			return
		}
		http.NotFound(w, r)
	})
	if err := k.File(context.Background(), release.Runtime, "v0.19.0", "cairo-linux-amd64", path); err == nil || !asked {
		t.Fatalf("asked %v, got %v", asked, err)
	}
}

func TestNoAttestationWarnsOrIsRefusedWhenRequired(t *testing.T) {
	k, warn, path := checker(t, http.NotFound)
	if err := k.File(context.Background(), release.Runtime, "v0.18.0", "cairo-linux-amd64", path); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warn.String(), "has no attestation: checked by its SHA-256 alone") {
		t.Errorf("warning: %q", warn)
	}
	k.Required = true
	if err := k.File(context.Background(), release.Runtime, "v0.18.0", "cairo-linux-amd64", path); err == nil || !strings.Contains(err.Error(), Require) {
		t.Errorf("required: %v", err)
	}
}

func TestUnreachableWarnsOrIsRefusedWhenRequired(t *testing.T) {
	k, warn, path := checker(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	})
	if err := k.File(context.Background(), release.Runtime, "v0.19.0", "cairo-linux-amd64", path); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warn.String(), "could not be checked") {
		t.Errorf("warning: %q", warn)
	}
	k.Required = true
	if err := k.File(context.Background(), release.Runtime, "v0.19.0", "cairo-linux-amd64", path); err == nil {
		t.Error("an unchecked file was taken where a check is required")
	}
	// Sigstore's roots that cannot be read are the same.
	k2, _, _ := checker(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) })
	k2.material, k2.err, k2.Required = nil, os.ErrDeadlineExceeded, true
	if err := k2.File(context.Background(), release.Runtime, "v0.19.0", "cairo-linux-amd64", path); err == nil || !strings.Contains(err.Error(), "Sigstore") {
		t.Errorf("roots: %v", err)
	}
}

func TestAnImageByItsTagIsNotChecked(t *testing.T) {
	k, warn, _ := checker(t, http.NotFound)
	if err := k.Image(context.Background(), release.Runtime, "v0.19.0", "ghcr.io/cairophp/cairo:0.19.0-php8.4"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warn.String(), "not named by its digest") {
		t.Errorf("warning: %q", warn)
	}
}
