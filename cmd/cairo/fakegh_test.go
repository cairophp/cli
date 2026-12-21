package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
)

// fakeGitHub serves the releases of Cairo and of the CLI as GitHub does:
// their list from the API, their files and SHA256SUMS as downloads.
type fakeGitHub struct {
	mu    sync.Mutex
	files map[string]map[string]map[string][]byte // repo => tag => asset => bytes
	// paths are bodies by path: Packagist's, PECL's, GitHub's archives,
	// which the tests serve on the same server.
	paths map[string][]byte
	// labels are the labels of the images of a repository of the registry.
	labels map[string]map[string]string
	*httptest.Server
}

// fakeDigest is what the fake registry says every image is.
const fakeDigest = "sha256:" + "ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12"

func newFakeGitHub(t *testing.T) *fakeGitHub {
	g := &fakeGitHub{files: map[string]map[string]map[string][]byte{}, paths: map[string][]byte{}, labels: map[string]map[string]string{
		"cairophp/cairo-builder": {"io.cairophp.cairo-build": "2"},
		"cairophp/cairo":         {"io.cairophp.cairo-ext": "1"},
	}}
	g.Server = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.Close)
	for _, tag := range []string{"v0.19.0", "v0.20.0"} {
		g.cairo(tag, "8.4", "8.5")
	}
	// Releases of numbers that the CLI knows: one older than it runs, and
	// one from before attestations, whose files are not the ones it pins.
	g.cairo("v0.17.0", "8.4")
	g.cairo("v0.18.0", "8.4")
	g.release("cairophp/cli", "v0.2.0", map[string][]byte{
		"cairo-" + runtime.GOOS + "-" + runtime.GOARCH: []byte("#!/bin/sh\necho the new cli\n"),
	})
	return g
}

// fakeRuntime is a runtime that says how it was run, and answers php -m.
func fakeRuntime(tag string) []byte {
	return []byte(`#!/bin/sh
if [ "$1" = php ] && [ "$2" = -m ]; then
  printf '[PHP Modules]\nCore\nctype\nZend OPcache\n\n[Zend Modules]\nZend OPcache\n'
  exit 0
fi
echo "runtime ` + tag + `: $* config=$CAIRO_CONFIG binary=$CAIRO_BINARY found=$CAIRO_CONFIG_FOUND"
`)
}

func (g *fakeGitHub) cairo(tag string, phps ...string) {
	assets := map[string][]byte{"cairo-skills.tar.gz": skillsArchive(tag)}
	for _, php := range phps {
		for _, arch := range []string{"amd64", "arm64"} {
			assets["cairo-php"+php+"-linux-"+arch] = fakeRuntime(tag)
		}
	}
	g.release("cairophp/cairo", tag, assets)
}

func (g *fakeGitHub) release(repo, tag string, assets map[string][]byte) {
	var sums bytes.Buffer
	names := make([]string, 0, len(assets))
	for name := range assets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		sum := sha256.Sum256(assets[name])
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	assets["SHA256SUMS"] = sums.Bytes()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.files[repo] == nil {
		g.files[repo] = map[string]map[string][]byte{}
	}
	g.files[repo][tag] = assets
}

func (g *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	path := strings.Trim(r.URL.Path, "/")
	// The registry of the images: a token, and the digest of any tag.
	if path == "token" {
		json.NewEncoder(w).Encode(map[string]string{"token": "t"})
		return
	}
	if body, ok := g.paths[r.URL.Path]; ok {
		w.Write(body)
		return
	}
	if strings.HasPrefix(path, "v2/") && r.Header.Get("Authorization") == "Bearer t" {
		w.Header().Set("Docker-Content-Digest", fakeDigest)
		g.registry(w, strings.TrimPrefix(path, "v2/"))
		return
	}
	if repo, ok := strings.CutPrefix(path, "repos/"); ok {
		repo = strings.TrimSuffix(repo, "/releases")
		var list []map[string]any
		for tag := range g.files[repo] {
			list = append(list, map[string]any{"tag_name": tag})
		}
		json.NewEncoder(w).Encode(list)
		return
	}
	// owner/repo/releases/download/tag/asset
	parts := strings.Split(path, "/")
	if len(parts) != 6 || parts[2] != "releases" || parts[3] != "download" {
		http.NotFound(w, r)
		return
	}
	data, ok := g.files[parts[0]+"/"+parts[1]][parts[4]][parts[5]]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Write(data)
}

// registry answers a manifest of an image with its configuration, and the
// configuration with the labels of the image's repository.
func (g *fakeGitHub) registry(w http.ResponseWriter, path string) {
	if repo, _, ok := strings.Cut(path, "/manifests/"); ok {
		sum := sha256.Sum256([]byte(repo))
		json.NewEncoder(w).Encode(map[string]any{"config": map[string]string{"digest": "sha256:" + hex.EncodeToString(sum[:])}})
		return
	}
	if repo, _, ok := strings.Cut(path, "/blobs/"); ok {
		json.NewEncoder(w).Encode(map[string]any{"config": map[string]any{"Labels": g.labels[repo]}})
	}
}

// serves has the server answer path with body.
func (g *fakeGitHub) serves(path string, body []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.paths[path] = body
}

// labelled gives the images of repo these labels, or none.
func (g *fakeGitHub) labelled(repo string, labels map[string]string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.labels[repo] = labels
}

func skillsArchive(tag string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, skill := range []string{"cairo", "cairo-laravel", "cairo-symfony"} {
		body := []byte(skill + " " + tag + "\n")
		tw.WriteHeader(&tar.Header{Name: "./" + skill + "/", Typeflag: tar.TypeDir, Mode: 0o755})
		tw.WriteHeader(&tar.Header{Name: "./" + skill + "/SKILL.md", Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))})
		tw.Write(body)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}
