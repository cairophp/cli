package release

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

var digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ImageDigest is the digest that the registry has for image now
// (ghcr.io/cairophp/cairo:0.18.0-php8.4), which a lock names it by: a tag
// can be moved, a digest is the bytes. The registry is ghcr.io, or what
// CAIRO_REGISTRY_URL names (a mirror, the tests').
func (c *Client) ImageDigest(ctx context.Context, image string) (string, error) {
	name, tag, ok := strings.Cut(strings.TrimPrefix(image, "ghcr.io/"), ":")
	if !ok || strings.Contains(tag, "@") {
		return "", fmt.Errorf("%s: not an image of ghcr.io by its tag", image)
	}
	base := strings.TrimRight(envOr("CAIRO_REGISTRY_URL", "https://ghcr.io"), "/")
	var tok struct {
		Token string `json:"token"`
	}
	if err := c.registryGet(ctx, http.MethodGet, base+"/token?scope=repository:"+name+":pull", nil, func(r *http.Response) error {
		return json.NewDecoder(r.Body).Decode(&tok)
	}); err != nil {
		return "", err
	}
	var digest string
	err := c.registryGet(ctx, http.MethodHead, base+"/v2/"+name+"/manifests/"+tag, map[string]string{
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
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s: %s", method, url, resp.Status)
	}
	return read(resp)
}
