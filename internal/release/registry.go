package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
)

var digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ErrNoSuchImage is the registry's answer for a tag it does not have.
var ErrNoSuchImage = errors.New("the registry has no such image")

// ImageDigest is the digest that the registry has for image now
// (ghcr.io/cairophp/cairo:0.18.0-php8.4, or composer:2 of Docker Hub),
// which a lock or a Dockerfile names it by: a tag can be moved, a digest is
// the bytes. The registry is ghcr.io, or what CAIRO_REGISTRY_URL names (a
// mirror, the tests'), and Docker Hub, or what CAIRO_DOCKERHUB_URL names.
func (c *Client) ImageDigest(ctx context.Context, image string) (string, error) {
	base, tokenURL, name, tag, err := registryOf(image)
	if err != nil {
		return "", err
	}
	var tok struct {
		Token string `json:"token"`
	}
	if err := c.registryGet(ctx, http.MethodGet, tokenURL, nil, func(r *http.Response) error {
		return json.NewDecoder(r.Body).Decode(&tok)
	}); err != nil {
		return "", err
	}
	var digest string
	err = c.registryGet(ctx, http.MethodHead, base+"/v2/"+name+"/manifests/"+tag, map[string]string{
		"Authorization": "Bearer " + tok.Token,
		"Accept": "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, " +
			"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json",
	}, func(r *http.Response) error {
		digest = r.Header.Get("Docker-Content-Digest")
		return nil
	})
	if err != nil {
		return "", err
	}
	if !digestRE.MatchString(digest) {
		return "", fmt.Errorf("%s: the registry named no digest", image)
	}
	return digest, nil
}

var hubNameRE = regexp.MustCompile(`^[a-z0-9]+([._-][a-z0-9]+)*(/[a-z0-9]+([._-][a-z0-9]+)*)?$`)

// registryOf is where image's tag is looked up: the registry, the URL of
// its anonymous token, the repository and the tag.
func registryOf(image string) (base, tokenURL, name, tag string, err error) {
	ref, tag, ok := strings.Cut(image, ":")
	if !ok || tag == "" || strings.ContainsAny(tag, "@/") {
		return "", "", "", "", fmt.Errorf("%s: not an image by its tag", image)
	}
	scope := func(name string) string { return "scope=repository:" + name + ":pull" }
	if name, ok := strings.CutPrefix(ref, "ghcr.io/"); ok {
		base = strings.TrimRight(envOr("CAIRO_REGISTRY_URL", "https://ghcr.io"), "/")
		return base, base + "/token?" + scope(name), name, tag, nil
	}
	if !hubNameRE.MatchString(ref) {
		return "", "", "", "", fmt.Errorf("%s: not an image of ghcr.io or Docker Hub", image)
	}
	if !strings.Contains(ref, "/") {
		ref = "library/" + ref
	}
	if base = os.Getenv("CAIRO_DOCKERHUB_URL"); base != "" {
		base = strings.TrimRight(base, "/")
		return base, base + "/token?" + scope(ref), ref, tag, nil
	}
	return "https://registry-1.docker.io", "https://auth.docker.io/token?service=registry.docker.io&" + scope(ref), ref, tag, nil
}

func (c *Client) registryGet(ctx context.Context, method, url string, header map[string]string, read func(*http.Response) error) error {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return err
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%s %s: %w", method, url, ErrNoSuchImage)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s: %s", method, url, resp.Status)
	}
	return read(resp)
}
