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

// The commit that its workflow ran at, as its certificate has it.
const recordedCommit = "f0b49a04e5a62250e0f60fb128004a73110fe311"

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
	if err := Verify(material, b, Identity("sigstore/sigstore-js", "v2.0.0", ReleaseWorkflow, recordedCommit), "sha512", digest); err != nil {
		t.Fatal(err)
	}
}

func TestABundleForAnotherFileIsRefused(t *testing.T) {
	material, b := recorded(t)
	digest, _ := hex.DecodeString(recordedSHA512)
	digest[0] ^= 1
	if err := Verify(material, b, Identity("sigstore/sigstore-js", "v2.0.0", ReleaseWorkflow, recordedCommit), "sha512", digest); err == nil {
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
		if err := Verify(material, b, Identity(id.repo, "v2.0.0", id.workflow, recordedCommit), "sha512", digest); err == nil {
			t.Errorf("%s %s vouched for sigstore-js's release.yml", id.repo, id.workflow)
		}
	}
	// A bundle that is none.
	if err := Verify(material, []byte(`{"mediaType":"x"}`), Identity("sigstore/sigstore-js", "v2.0.0", ReleaseWorkflow, recordedCommit), "sha512", digest); err == nil {
		t.Error("no bundle vouched")
	}
}

// The workflow on main vouched for every release it made: an attestation
// is a release's only at the commit that the release's tag names.
func TestABundleOfAnotherCommitIsRefused(t *testing.T) {
	material, b := recorded(t)
	digest, _ := hex.DecodeString(recordedSHA512)
	for _, commit := range []string{strings.Repeat("0", 40), recordedCommit[:39] + "0", ""} {
		if err := Verify(material, b, Identity("sigstore/sigstore-js", "v2.0.0", ReleaseWorkflow, commit), "sha512", digest); err == nil {
			t.Errorf("the attestation of commit %s vouched at commit %q", recordedCommit, commit)
		}
	}
}

// What GitHub serves the checker: the release's bundle and the API's, and
// the commit of a tag where the test's handler has none.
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

// tagged answers GitHub's question for the commit of a tag.
func tagged(w http.ResponseWriter, r *http.Request) bool {
	if !strings.Contains(r.URL.Path, "/git/ref/tags/") {
		return false
	}
	w.Write([]byte(`{"object":{"type":"commit","sha":"` + recordedCommit + `"}}`))
	return true
}

// An attestation that is there and does not vouch is refused whatever the
// release and the setting.
func TestARefusedBundleIsRefusedEvenUnrequired(t *testing.T) {
	_, b := recorded(t)
	k, _, path := checker(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case tagged(w, r):
		case strings.HasSuffix(r.URL.Path, "/"+Bundle):
			w.Write(b)
		default:
			http.NotFound(w, r)
		}
	})
	for _, mode := range []Mode{ByRelease, Always, Never} {
		for _, tag := range []string{"v0.18.0", "v0.19.0"} {
			k.Mode = mode
			err := k.File(context.Background(), release.Runtime, tag, "cairo-linux-amd64", path)
			if err == nil || !strings.Contains(err.Error(), "not vouched for") {
				t.Errorf("mode %d, %s: got %v", mode, tag, err)
			}
		}
	}
}

func TestTheAPIsBundleIsAskedForWhereTheReleaseHasNone(t *testing.T) {
	_, b := recorded(t)
	asked := false
	k, _, path := checker(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case tagged(w, r):
		case strings.HasPrefix(r.URL.Path, "/repos/cairophp/cairo/attestations/sha256:"):
			asked = true
			w.Write([]byte(`{"attestations":[{"bundle":` + string(b) + `}]}`))
		default:
			http.NotFound(w, r)
		}
	})
	err := k.File(context.Background(), release.Runtime, "v0.19.0", "cairo-linux-amd64", path)
	if err == nil || !asked || !strings.Contains(err.Error(), "not vouched for") {
		t.Fatalf("asked %v, got %v", asked, err)
	}
}

// A release from before attestations has none and is taken with a word.
// Every release after the last such one has them: one that shows none is
// refused, unless the setting takes it.
func TestNoAttestationByRelease(t *testing.T) {
	for _, c := range []struct {
		repo, tag string
		mode      Mode
		refused   string // "" where it is taken with a warning
	}{
		{release.Runtime, "v0.18.0", ByRelease, ""},
		{release.Runtime, "v0.17.0", ByRelease, ""},
		{release.CLI, "v0.1.1", ByRelease, ""},
		{release.Runtime, "v0.18.1", ByRelease, "Every release after 0.18.0 is attested"},
		{release.Runtime, "v0.19.0-rc.1", ByRelease, "Every release after 0.18.0 is attested"},
		{release.Runtime, "v1.0.0", ByRelease, "CAIRO_REQUIRE_ATTESTATION=0 takes it"},
		{release.CLI, "v0.2.0", ByRelease, "Every release after 0.1.1 is attested"},
		{release.Runtime, "main", ByRelease, "not used"},      // a tag that is no version
		{"cairophp/another", "v0.1.0", ByRelease, "not used"}, // a repository not known here
		{release.Runtime, "v0.18.0", Always, Require + "=1 refuses it"},
		{release.Runtime, "v0.19.0", Always, Require + "=1 refuses it"},
		{release.Runtime, "v0.19.0", Never, ""},
		{release.CLI, "v0.2.0", Never, ""},
	} {
		k, warn, path := checker(t, http.NotFound)
		k.Mode = c.mode
		err := k.File(context.Background(), c.repo, c.tag, "cairo-linux-amd64", path)
		switch {
		case c.refused == "" && (err != nil || !strings.Contains(warn.String(), "has no attestation: checked by its SHA-256 alone")):
			t.Errorf("%s %s, mode %d: got %v, warning %q", c.repo, c.tag, c.mode, err, warn)
		case c.refused != "" && (err == nil || !strings.Contains(err.Error(), "has no attestation") || !strings.Contains(err.Error(), c.refused)):
			t.Errorf("%s %s, mode %d: got %v, want a refusal with %q", c.repo, c.tag, c.mode, err, c.refused)
		}
	}
}

// A check that could not be made is as none: GitHub out of reach, Sigstore's
// roots, the commit of the tag.
func TestUncheckedByRelease(t *testing.T) {
	_, b := recorded(t)
	down := func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", http.StatusBadGateway) }
	noCommit := func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/"+Bundle) {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}
	noRoots := func(w http.ResponseWriter, r *http.Request) {
		if !tagged(w, r) {
			noCommit(w, r)
		}
	}
	for name, c := range map[string]struct {
		serve http.HandlerFunc
		roots error
		says  string
	}{
		"GitHub is down":   {down, nil, "could not be checked"},
		"the tag's commit": {noCommit, nil, "could not be checked: the commit of"},
		"Sigstore's roots": {noRoots, os.ErrDeadlineExceeded, "could not be checked: Sigstore's roots"},
	} {
		check := func(tag string, mode Mode) (error, string) {
			k, warn, path := checker(t, c.serve)
			k.Mode = mode
			if c.roots != nil {
				k.material, k.err = nil, c.roots
			}
			return k.File(context.Background(), release.Runtime, tag, "cairo-linux-amd64", path), warn.String()
		}
		if err, warn := check("v0.18.0", ByRelease); err != nil || !strings.Contains(warn, c.says) {
			t.Errorf("%s, an older release: got %v, warning %q", name, err, warn)
		}
		if err, _ := check("v0.19.0", ByRelease); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s, a release that is attested: got %v", name, err)
		}
		if err, _ := check("v0.18.0", Always); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s, required: got %v", name, err)
		}
		if err, warn := check("v0.19.0", Never); err != nil || !strings.Contains(warn, c.says) {
			t.Errorf("%s, not required: got %v, warning %q", name, err, warn)
		}
	}
}

// The commit of a tag: a tag that names it, an annotated tag that names it
// through its own object, and nothing else.
func TestTheCommitOfATag(t *testing.T) {
	other := strings.Repeat("ab", 20)
	for name, c := range map[string]struct {
		ref, tag string // what GitHub answers for the ref, and for the tag's object
		want     string // "" where there is none
	}{
		"a tag":                  {`{"object":{"type":"commit","sha":"` + recordedCommit + `"}}`, "", recordedCommit},
		"an annotated tag":       {`{"object":{"type":"tag","sha":"` + other + `"}}`, `{"object":{"type":"commit","sha":"` + recordedCommit + `"}}`, recordedCommit},
		"a tag of a tag":         {`{"object":{"type":"tag","sha":"` + other + `"}}`, `{"object":{"type":"tag","sha":"` + other + `"}}`, ""},
		"a tag of a tree":        {`{"object":{"type":"tree","sha":"` + other + `"}}`, "", ""},
		"no commit":              {`{"object":{"type":"commit","sha":"../../x"}}`, "", ""},
		"an object that is none": {`{"object":{"type":"tag","sha":"../../x"}}`, "", ""},
		"nothing":                {`{}`, "", ""},
	} {
		k, _, _ := checker(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/repos/cairophp/cairo/git/ref/tags/v0.19.0":
				w.Write([]byte(c.ref))
			case "/repos/cairophp/cairo/git/tags/" + other:
				w.Write([]byte(c.tag))
			default:
				http.NotFound(w, r)
			}
		})
		got, err := k.commitOf(context.Background(), release.Runtime, "v0.19.0")
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
}

// An image that the lock names by its tag has no digest to check.
func TestAnImageByItsTagIsNotChecked(t *testing.T) {
	k, warn, _ := checker(t, http.NotFound)
	if err := k.Image(context.Background(), release.Runtime, "v0.18.0", "ghcr.io/cairophp/cairo:0.18.0-php8.4"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warn.String(), "names it by its tag") {
		t.Errorf("warning: %q", warn)
	}
	err := k.Image(context.Background(), release.Runtime, "v0.19.0", "ghcr.io/cairophp/cairo:0.19.0-php8.4")
	if err == nil || !strings.Contains(err.Error(), "names it by its tag") {
		t.Errorf("an image of a release that is attested, by its tag: %v", err)
	}
}
