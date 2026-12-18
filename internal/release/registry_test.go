package release

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

// The digest is the registry's for the tag, asked with its token; anything
// that is no sha256 digest is refused.
func TestImageDigest(t *testing.T) {
	digest := "sha256:" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	answer := digest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token" && r.URL.Query().Get("scope") == "repository:cairophp/cairo:pull":
			w.Write([]byte(`{"token":"t"}`))
		case r.URL.Path == "/v2/cairophp/cairo/manifests/0.18.0-php8.4" && r.Method == http.MethodHead && r.Header.Get("Authorization") == "Bearer t":
			w.Header().Set("Docker-Content-Digest", answer)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("CAIRO_REGISTRY_URL", srv.URL)
	c := &Client{HTTP: srv.Client()}
	if got, err := c.ImageDigest(context.Background(), "ghcr.io/cairophp/cairo:0.18.0-php8.4"); got != digest || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
	answer = "sha256:short"
	if _, err := c.ImageDigest(context.Background(), "ghcr.io/cairophp/cairo:0.18.0-php8.4"); err == nil {
		t.Error("a digest that is none was taken")
	}
	if _, err := c.ImageDigest(context.Background(), "ghcr.io/cairophp/cairo:0.18.0-php8.4@"+digest); err == nil {
		t.Error("an image named by its digest was looked up again")
	}
}

// An image of Docker Hub is looked up there, under library/ for an
// official one; an image of another registry is not looked up at all.
func TestImageDigestOfDockerHub(t *testing.T) {
	digest := "sha256:" + "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token" && r.URL.Query().Get("scope") == "repository:library/composer:pull":
			w.Write([]byte(`{"token":"t"}`))
		case r.URL.Path == "/v2/library/composer/manifests/2" && r.Header.Get("Authorization") == "Bearer t":
			w.Header().Set("Docker-Content-Digest", digest)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("CAIRO_DOCKERHUB_URL", srv.URL)
	c := &Client{HTTP: srv.Client()}
	if got, err := c.ImageDigest(context.Background(), "composer:2"); got != digest || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
	for _, image := range []string{"evil.example/x:1", "composer", "Composer:2", "composer:2/x"} {
		if _, err := c.ImageDigest(context.Background(), image); err == nil {
			t.Errorf("%s was looked up", image)
		}
	}
}

// The labels are those of the image's configuration, of the Linux image
// for this machine where the tag names a list of them; by the digest where
// the image has one.
func TestImageLabels(t *testing.T) {
	cfg := "sha256:" + strings.Repeat("c", 64)
	mine := "sha256:" + strings.Repeat("1", 64)
	other := "sha256:" + strings.Repeat("2", 64)
	pinned := "sha256:" + strings.Repeat("3", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Write([]byte(`{"token":"t"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer t" {
			http.Error(w, "no token", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v2/cairophp/cairo-builder/manifests/0.19.0-php8.4", "/v2/cairophp/cairo-builder/manifests/" + pinned:
			fmt.Fprintf(w, `{"manifests":[{"digest":%q,"platform":{"os":"unknown","architecture":"unknown"}},`+
				`{"digest":%q,"platform":{"os":"linux","architecture":"s390x"}},{"digest":%q,"platform":{"os":"linux","architecture":%q}}]}`,
				other, other, mine, runtime.GOARCH)
		case "/v2/cairophp/cairo-builder/manifests/" + mine:
			fmt.Fprintf(w, `{"config":{"digest":%q}}`, cfg)
		case "/v2/cairophp/cairo-builder/blobs/" + cfg:
			w.Write([]byte(`{"config":{"Labels":{"io.cairophp.cairo-build":"2"}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("CAIRO_REGISTRY_URL", srv.URL)
	c := &Client{HTTP: srv.Client()}
	for _, image := range []string{"ghcr.io/cairophp/cairo-builder:0.19.0-php8.4", "ghcr.io/cairophp/cairo-builder:0.19.0-php8.4@" + pinned} {
		labels, err := c.ImageLabels(context.Background(), image)
		if err != nil || labels["io.cairophp.cairo-build"] != "2" {
			t.Errorf("%s: %v, %v", image, labels, err)
		}
	}
	for _, image := range []string{"ghcr.io/cairophp/cairo-builder:0.18.0-php8.4", "ghcr.io/cairophp/cairo-builder:0.19.0-php8.4@sha256:x"} {
		if _, err := c.ImageLabels(context.Background(), image); err == nil {
			t.Errorf("%s: labels of an image the registry does not have", image)
		}
	}
}
