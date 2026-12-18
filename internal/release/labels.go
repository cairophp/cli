package release

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
)

// The kinds of manifest a registry answers with: of one image, or a list
// of them, one for each platform.
var manifestTypes = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"

// ImageLabels are the labels of image (by its tag, or its tag and digest)
// as its registry has them, of its Linux image for this machine's
// architecture where the tag has one for several: what an image of Cairo's
// says it can do (io.cairophp.cairo-build), read without Docker. They
// choose how a build is written, nothing that runs: what the build pulls
// is pinned by its digest, and Docker checks it.
func (c *Client) ImageLabels(ctx context.Context, image string) (map[string]string, error) {
	tagged, digest, _ := strings.Cut(image, "@")
	base, tokenURL, name, ref, err := registryOf(tagged)
	if err != nil {
		return nil, err
	}
	if digest != "" {
		if !digestRE.MatchString(digest) {
			return nil, fmt.Errorf("%s: not a digest", image)
		}
		ref = digest
	}
	token, err := c.registryToken(ctx, tokenURL)
	if err != nil {
		return nil, err
	}
	var m struct {
		Config    struct{ Digest string }
		Manifests []platformImage
	}
	get := func(path string, v any) error {
		return c.registryGet(ctx, http.MethodGet, base+"/v2/"+name+path, map[string]string{
			"Authorization": "Bearer " + token, "Accept": manifestTypes,
		}, func(r *http.Response) error {
			return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
		})
	}
	if err := get("/manifests/"+ref, &m); err != nil {
		return nil, err
	}
	if len(m.Manifests) > 0 {
		one := platformOf(m.Manifests)
		if one == "" {
			return nil, fmt.Errorf("%s has no image for Linux", image)
		}
		if err := get("/manifests/"+one, &m); err != nil {
			return nil, err
		}
	}
	if !digestRE.MatchString(m.Config.Digest) {
		return nil, fmt.Errorf("%s: the registry named no configuration", image)
	}
	var config struct {
		Config struct{ Labels map[string]string }
	}
	if err := get("/blobs/"+m.Config.Digest, &config); err != nil {
		return nil, err
	}
	return config.Config.Labels, nil
}

// platformImage is an entry of a list of images, one for each platform.
type platformImage struct {
	Digest   string
	Platform struct{ OS, Architecture string }
}

// platformOf is the digest of the Linux image for this machine's
// architecture among those of a list, or else of its first Linux image.
func platformOf(list []platformImage) string {
	first := ""
	for _, m := range list {
		if m.Platform.OS != "linux" || !digestRE.MatchString(m.Digest) {
			continue
		}
		if m.Platform.Architecture == runtime.GOARCH {
			return m.Digest
		}
		if first == "" {
			first = m.Digest
		}
	}
	return first
}

// registryToken is an anonymous token of the registry for pulling.
func (c *Client) registryToken(ctx context.Context, tokenURL string) (string, error) {
	var tok struct {
		Token string `json:"token"`
	}
	err := c.registryGet(ctx, http.MethodGet, tokenURL, nil, func(r *http.Response) error {
		return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&tok)
	})
	return tok.Token, err
}
