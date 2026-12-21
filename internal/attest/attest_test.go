package attest

import (
	"bytes"
	"context"
	"crypto/sha256"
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

// The ref its workflow ran at, as its certificate has it.
const recordedRef = "refs/heads/main"

// The name of the file it is for, as its statement has it.
const recordedName = "pkg:npm/sigstore@2.0.0"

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
	if err := Verify(material, b, identity("sigstore/sigstore-js", ReleaseWorkflow, recordedRef, recordedCommit), recordedName, "sha512", digest); err != nil {
		t.Fatal(err)
	}
}

func TestABundleForAnotherFileIsRefused(t *testing.T) {
	material, b := recorded(t)
	digest, _ := hex.DecodeString(recordedSHA512)
	digest[0] ^= 1
	if err := Verify(material, b, identity("sigstore/sigstore-js", ReleaseWorkflow, recordedRef, recordedCommit), recordedName, "sha512", digest); err == nil {
		t.Fatal("a bundle of another file vouched for this one")
	}
}

// A release's file is its workflow's at the tag: the same workflow run on
// main, at the tag's commit, does not vouch for it.
func TestARunOnMainIsRefused(t *testing.T) {
	material, b := recorded(t)
	digest, _ := hex.DecodeString(recordedSHA512)
	for _, workflow := range []string{ReleaseWorkflow, ImageWorkflow} {
		if err := Verify(material, b, Identity("sigstore/sigstore-js", "v2.0.0", workflow, recordedCommit), recordedName, "sha512", digest); err == nil {
			t.Errorf("%s run on main vouched for the release v2.0.0", workflow)
		}
	}
	if err := Verify(material, b, identity("sigstore/sigstore-js", ReleaseWorkflow, "refs/tags/v2.0.0", recordedCommit), recordedName, "sha512", digest); err == nil {
		t.Error("a run on main passed for one at the tag")
	}
}

// One attestation covers every file of a release run: it is a file's only
// under the file's own name.
func TestABundleForAnotherNameIsRefused(t *testing.T) {
	material, b := recorded(t)
	digest, _ := hex.DecodeString(recordedSHA512)
	for _, name := range []string{"pkg:npm/sigstore@1.9.0", "cairo-php8.3-linux-amd64", ""} {
		if err := Verify(material, b, identity("sigstore/sigstore-js", ReleaseWorkflow, recordedRef, recordedCommit), name, "sha512", digest); err == nil {
			t.Errorf("the attestation of %s vouched for %q", recordedName, name)
		}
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
		if err := Verify(material, b, identity(id.repo, id.workflow, recordedRef, recordedCommit), recordedName, "sha512", digest); err == nil {
			t.Errorf("%s %s vouched for sigstore-js's release.yml", id.repo, id.workflow)
		}
	}
	// A bundle that is none.
	if err := Verify(material, []byte(`{"mediaType":"x"}`), identity("sigstore/sigstore-js", ReleaseWorkflow, recordedRef, recordedCommit), recordedName, "sha512", digest); err == nil {
		t.Error("no bundle vouched")
	}
}

// The workflow on main vouched for every release it made: an attestation
// is a release's only at the commit that the release's tag names.
func TestABundleOfAnotherCommitIsRefused(t *testing.T) {
	material, b := recorded(t)
	digest, _ := hex.DecodeString(recordedSHA512)
	for _, commit := range []string{strings.Repeat("0", 40), recordedCommit[:39] + "0", ""} {
		if err := Verify(material, b, identity("sigstore/sigstore-js", ReleaseWorkflow, recordedRef, commit), recordedName, "sha512", digest); err == nil {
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
		for _, tag := range []string{"v0.19.0", "v1.0.0"} {
			k.Mode = mode
			_, err := k.File(context.Background(), release.Runtime, tag, "cairo-linux-amd64", path)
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
	_, err := k.File(context.Background(), release.Runtime, "v0.19.0", "cairo-linux-amd64", path)
	if err == nil || !asked || !strings.Contains(err.Error(), "not vouched for") {
		t.Fatalf("asked %v, got %v", asked, err)
	}
}

// Every release but those from before attestations has one: one that shows
// none is refused, unless the setting takes it.
func TestNoAttestationByRelease(t *testing.T) {
	for _, c := range []struct {
		repo, tag string
		mode      Mode
		refused   string // "" where it is taken with a warning
	}{
		{release.Runtime, "v0.18.1", ByRelease, "Every release after 0.18.0 is attested"},
		{release.Runtime, "v0.17.9", ByRelease, "Every release after 0.18.0 is attested"},
		{release.Runtime, "v0.10.0-x", ByRelease, "Every release after 0.18.0 is attested"},
		{release.Runtime, "v0.19.0-rc.1", ByRelease, "needs GitHub and Sigstore once on this machine"},
		{release.Runtime, "v1.0.0", ByRelease, "CAIRO_REQUIRE_ATTESTATION=0 takes it"},
		{release.CLI, "v0.2.0", ByRelease, "Every release after 0.1.1 is attested"},
		{release.CLI, "v0.1.0-x", ByRelease, "Every release after 0.1.1 is attested"},
		{release.Runtime, "main", ByRelease, "not used"},      // a tag that is no version
		{"cairophp/another", "v0.1.0", ByRelease, "not used"}, // a repository not known here
		{release.Runtime, "v0.19.0", Always, Require + "=1 refuses it"},
		{release.Runtime, "v0.18.0", Always, Require + "=1 refuses it"},
		{release.Runtime, "v0.19.0", Never, ""},
		{release.CLI, "v0.2.0", Never, ""},
	} {
		k, warn, path := checker(t, http.NotFound)
		k.Mode = c.mode
		vouched, err := k.File(context.Background(), c.repo, c.tag, "cairo-linux-amd64", path)
		switch {
		case vouched:
			t.Errorf("%s %s, mode %d: vouched for with no attestation", c.repo, c.tag, c.mode)
		case c.refused == "" && (err != nil || !strings.Contains(warn.String(), "has no attestation: checked by its SHA-256 alone")):
			t.Errorf("%s %s, mode %d: got %v, warning %q", c.repo, c.tag, c.mode, err, warn)
		case c.refused != "" && (err == nil || !strings.Contains(err.Error(), "has no attestation") || !strings.Contains(err.Error(), c.refused)):
			t.Errorf("%s %s, mode %d: got %v, want a refusal with %q", c.repo, c.tag, c.mode, err, c.refused)
		}
	}
}

// A release from before attestations is vouched for by the SHA256SUMS it
// was published with, whatever the setting but =1: a SHA256SUMS that is
// not that one, or that lists another file, is refused.
func TestARunToBeforeAttestationsGoesByItsPin(t *testing.T) {
	sums := []byte("")
	k, warn, path := checker(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/v0.9.0/SHA256SUMS") {
			w.Write(sums)
			return
		}
		http.NotFound(w, r)
	})
	mine, _ := os.ReadFile(path)
	listed := sha256.Sum256(mine)
	good := []byte(hex.EncodeToString(listed[:]) + "  cairo-linux-amd64\n" + strings.Repeat("0", 64) + "  cairo-linux-arm64\n")
	pin := sha256.Sum256(good)
	before["cairophp/test"] = map[string]string{"v0.9.0": hex.EncodeToString(pin[:])}
	t.Cleanup(func() { delete(before, "cairophp/test") })
	for _, c := range []struct {
		sums    []byte
		asset   string
		mode    Mode
		refused string
	}{
		{good, "cairo-linux-amd64", ByRelease, ""},
		{good, "cairo-linux-amd64", Never, ""},
		{good, "cairo-linux-arm64", ByRelease, "is not the file that the SHA256SUMS of cairophp/test v0.9.0 lists"},
		{good, "cairo-linux-arm64", Never, "is not the file that the SHA256SUMS of cairophp/test v0.9.0 lists"},
		{append(good, '\n'), "cairo-linux-amd64", ByRelease, "is not the one it was released with"},
		{append(good, '\n'), "cairo-linux-amd64", Never, "is not the one it was released with"},
		{good, "cairo-linux-amd64", Always, "has no attestation, and " + Require + "=1 refuses it"},
	} {
		sums = c.sums
		warn.Reset()
		k.Mode = c.mode
		vouched, err := k.File(context.Background(), "cairophp/test", "v0.9.0", c.asset, path)
		switch {
		case c.refused == "" && (err != nil || !vouched || warn.Len() != 0):
			t.Errorf("%s, mode %d: got %v, %v, warning %q", c.asset, c.mode, vouched, err, warn)
		case c.refused != "" && (err == nil || vouched || !strings.Contains(err.Error(), c.refused)):
			t.Errorf("%s, mode %d: got %v, %v; want a refusal with %q", c.asset, c.mode, vouched, err, c.refused)
		}
	}
	// Out of reach, the SHA256SUMS is no check: a warning, and not vouched for.
	sums = nil
	k.GitHub.Download = "http://127.0.0.1:1"
	k.Mode = ByRelease
	if vouched, err := k.File(context.Background(), "cairophp/test", "v0.9.0", "cairo-linux-amd64", path); err != nil || vouched || !strings.Contains(warn.String(), "could not be checked") {
		t.Errorf("out of reach: %v, %v, warning %q", vouched, err, warn)
	}
}

// The pin of 0.18.0 is the SHA-256 of the SHA256SUMS it was published with.
func TestThePinsAreThoseOfTheReleases(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "v0.18.0.SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != before[release.Runtime]["v0.18.0"] {
		t.Error("the pin of 0.18.0 is not its SHA256SUMS's")
	}
	if len(before[release.Runtime]) != 1 || len(before[release.CLI]) != 2 || len(beforeImages) != 16 {
		t.Errorf("pins: %d of the runtime, %d of the CLI, %d images", len(before[release.Runtime]), len(before[release.CLI]), len(beforeImages))
	}
	for image, digest := range beforeImages {
		if !strings.HasPrefix(image, "ghcr.io/cairophp/cairo") || !strings.Contains(image, ":0.18.0-php") || len(digest) != len("sha256:")+64 {
			t.Errorf("%s: %s", image, digest)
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
			_, err := k.File(context.Background(), release.Runtime, tag, "cairo-linux-amd64", path)
			return err, warn.String()
		}
		if err, _ := check("v0.19.0", ByRelease); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s, a release that is attested: got %v", name, err)
		}
		if err, _ := check("v0.19.0", Always); err == nil || !strings.Contains(err.Error(), c.says) {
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

// An image that a lock names by its tag alone: one of 0.18.0 by the digest
// it was published with (PinnedImage), one of 0.18.0 that has no pin
// refused, and one of a later release refused: it has no digest to check.
func TestAnImageByItsTag(t *testing.T) {
	k, _, _ := checker(t, http.NotFound)
	if vouched, err := k.Image(context.Background(), release.Runtime, "v0.18.0", "ghcr.io/cairophp/cairo:0.18.0-php8.4"); err != nil || !vouched {
		t.Errorf("0.18.0's own: %v, %v", vouched, err)
	}
	if got, err := PinnedImage(release.Runtime, "v0.18.0", "ghcr.io/cairophp/cairo:0.18.0-php8.4"); err != nil || got != "ghcr.io/cairophp/cairo:0.18.0-php8.4@"+beforeImages["ghcr.io/cairophp/cairo:0.18.0-php8.4"] {
		t.Errorf("PinnedImage: %q, %v", got, err)
	}
	for _, image := range []string{"ghcr.io/cairophp/cairo:0.18.0-php8.2", "ghcr.io/cairophp/cairo:0.18.0-php8.2@sha256:" + strings.Repeat("ab", 32)} {
		if vouched, err := k.Image(context.Background(), release.Runtime, "v0.18.0", image); err == nil || vouched || !strings.Contains(err.Error(), "is no image that cairophp/cairo v0.18.0 was published with") {
			t.Errorf("%s: %v, %v", image, vouched, err)
		}
	}
	if got, err := PinnedImage(release.Runtime, "v0.19.0", "ghcr.io/cairophp/cairo:0.19.0-php8.4"); err != nil || got != "ghcr.io/cairophp/cairo:0.19.0-php8.4" {
		t.Errorf("PinnedImage of a release with no pins: %q, %v", got, err)
	}
	_, err := k.Image(context.Background(), release.Runtime, "v0.19.0", "ghcr.io/cairophp/cairo:0.19.0-php8.4")
	if err == nil || !strings.Contains(err.Error(), "names it by its tag") {
		t.Errorf("an image of a release that is attested, by its tag: %v", err)
	}
}

// An image of 0.18.0 is vouched for by the digest it was published with,
// and refused by any other, whatever the setting but =1.
func TestAnImageOfBeforeAttestationsGoesByItsPin(t *testing.T) {
	k, _, _ := checker(t, http.NotFound)
	const tagged = "ghcr.io/cairophp/cairo-builder:0.18.0-php8.4-rust"
	pin := beforeImages[tagged]
	other := "sha256:" + strings.Repeat("ab", 32)
	for _, mode := range []Mode{ByRelease, Never} {
		k.Mode = mode
		if vouched, err := k.Image(context.Background(), release.Runtime, "v0.18.0", tagged+"@"+pin); err != nil || !vouched {
			t.Errorf("mode %d, its own digest: %v, %v", mode, vouched, err)
		}
		if vouched, err := k.Image(context.Background(), release.Runtime, "v0.18.0", tagged+"@"+other); err == nil || vouched || !strings.Contains(err.Error(), "is not the image") {
			t.Errorf("mode %d, another digest: %v, %v", mode, vouched, err)
		}
	}
	k.Mode = Always
	if _, err := k.Image(context.Background(), release.Runtime, "v0.18.0", tagged+"@"+pin); err == nil {
		t.Error("=1 took an image with no attestation")
	}
}

// The name an image's attestation is made for: the image without its tag
// or digest, a registry's port kept.
func TestRepository(t *testing.T) {
	for image, want := range map[string]string{
		"ghcr.io/cairophp/cairo:0.19.0-php8.4@sha256:ab": "ghcr.io/cairophp/cairo",
		"ghcr.io/cairophp/cairo-builder:0.19.0-php8.4":   "ghcr.io/cairophp/cairo-builder",
		"localhost:5000/cairo@sha256:ab":                 "localhost:5000/cairo",
		"ghcr.io/cairophp/cairo":                         "ghcr.io/cairophp/cairo",
	} {
		if got := Repository(image); got != want {
			t.Errorf("%s: %s", image, got)
		}
	}
}
