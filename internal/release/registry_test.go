package release

import (
	"context"
	"net/http"
	"net/http/httptest"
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
