// Package release reads the releases of a GitHub repository (Cairo's, the
// CLI's own) and downloads their assets, each checked against the release's
// SHA256SUMS before it is used.
package release

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	// Runtime is the repository of the Cairo runtime.
	Runtime = "cairophp/cairo"
	// CLI is the repository of this command.
	CLI = "cairophp/cli"
	// Sums is the asset of a release that has the SHA-256 of the others.
	Sums = "SHA256SUMS"

	maxJSON = 4 << 20
	maxSums = 1 << 20
)

// Client reads releases from GitHub, or from what CAIRO_GITHUB_API and
// CAIRO_GITHUB_URL name (a mirror).
type Client struct {
	API      string // https://api.github.com
	Download string // https://github.com
	Token    string // GITHUB_TOKEN, for GitHub's rate limit; sent to API alone
	HTTP     *http.Client
}

// New is a client for GitHub, or for the mirror the environment names.
func New() *Client {
	return &Client{
		API:      strings.TrimRight(envOr("CAIRO_GITHUB_API", "https://api.github.com"), "/"),
		Download: strings.TrimRight(envOr("CAIRO_GITHUB_URL", "https://github.com"), "/"),
		Token:    os.Getenv("GITHUB_TOKEN"),
		HTTP:     &http.Client{Timeout: 0}, // each call has a deadline: CallTimeout, or a download's Timeout
	}
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// A Release is a published release of a repository.
type Release struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// Releases lists the published releases of repo, newest first by version.
func (c *Client) Releases(ctx context.Context, repo string) ([]Release, error) {
	var all []Release
	for page := 1; page <= 5; page++ {
		var got []Release
		url := fmt.Sprintf("%s/repos/%s/releases?per_page=100&page=%d", c.API, repo, page)
		if err := c.getJSON(ctx, url, &got); err != nil {
			return nil, err
		}
		for _, r := range got {
			if !r.Draft && semver.IsValid(r.Tag) {
				all = append(all, r)
			}
		}
		if len(got) < 100 {
			break
		}
	}
	sortNewest(all)
	return all, nil
}

func sortNewest(rs []Release) {
	for i := 1; i < len(rs); i++ {
		for j := i; j > 0 && semver.Compare(rs[j].Tag, rs[j-1].Tag) > 0; j-- {
			rs[j], rs[j-1] = rs[j-1], rs[j]
		}
	}
}

// Resolve picks the release that spec names among rs: "" is the newest
// stable one, "0.18" the newest 0.18.x, "0.18.1" or "v0.18.1" that one. A
// prerelease is picked only when spec names it.
func Resolve(rs []Release, spec string) (string, error) {
	spec = strings.TrimSpace(spec)
	if spec != "" && !strings.HasPrefix(spec, "v") {
		spec = "v" + spec
	}
	if spec != "" && !semver.IsValid(spec) {
		return "", fmt.Errorf("%q is not a version (want 0.18 or 0.18.1)", strings.TrimPrefix(spec, "v"))
	}
	exact := spec != "" && semver.Canonical(spec) == spec
	for _, r := range rs {
		switch {
		case exact && r.Tag == spec:
			return r.Tag, nil
		case exact:
			continue
		case r.Prerelease:
			continue
		case spec == "" || semver.MajorMinor(r.Tag) == semver.MajorMinor(spec):
			return r.Tag, nil
		}
	}
	if spec == "" {
		return "", errors.New("no release found")
	}
	return "", fmt.Errorf("no release %s", strings.TrimPrefix(spec, "v"))
}

// Minor is the "0.18" of a tag "v0.18.1".
func Minor(tag string) string { return strings.TrimPrefix(semver.MajorMinor(tag), "v") }

// Newer says whether tag a is a later version than tag b.
func Newer(a, b string) bool { return semver.Compare(a, b) > 0 }

// Sums reads the SHA256SUMS of a release: asset name => hex digest.
func (c *Client) Sums(ctx context.Context, repo, tag string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	body, err := c.open(ctx, c.assetURL(repo, tag, Sums), false)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	sums := map[string]string{}
	sc := bufio.NewScanner(io.LimitReader(body, maxSums))
	for sc.Scan() {
		sum, name, ok := strings.Cut(strings.TrimSpace(sc.Text()), "  ")
		if !ok {
			continue
		}
		if b, err := hex.DecodeString(sum); err == nil && len(b) == sha256.Size {
			sums[strings.TrimPrefix(name, "*")] = sum
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s of %s %s: %w", Sums, repo, tag, err)
	}
	if len(sums) == 0 {
		return nil, fmt.Errorf("%s of %s %s lists no file", Sums, repo, tag)
	}
	return sums, nil
}

// Fetch downloads an asset of a release into dst, at most max bytes, and
// keeps it only when its SHA-256 is want: dst is written whole or not at
// all.
func (c *Client) Fetch(ctx context.Context, repo, tag, asset, want, dst string, max int64) error {
	body, err := c.open(ctx, c.assetURL(repo, tag, asset), false)
	if err != nil {
		return err
	}
	defer body.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(body, max+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("download %s: %w", asset, err)
	}
	if n > max {
		return fmt.Errorf("download %s: larger than %d bytes", asset, max)
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, want) {
		return fmt.Errorf("%s of %s %s: SHA-256 is %s, want %s: not used", asset, repo, tag, got, want)
	}
	return os.Rename(tmp.Name(), dst)
}

func (c *Client) assetURL(repo, tag, asset string) string {
	// Each part is one segment of the path, whatever a lock says.
	return fmt.Sprintf("%s/%s/releases/download/%s/%s", c.Download, repo, url.PathEscape(tag), url.PathEscape(asset))
}

func (c *Client) getJSON(ctx context.Context, url string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	body, err := c.open(ctx, url, true)
	if err != nil {
		return err
	}
	defer body.Close()
	return json.NewDecoder(io.LimitReader(body, maxJSON)).Decode(v)
}

// open GETs url and returns its body once the answer is a 200. The token
// goes to the API alone: an asset's download redirects to another host.
func (c *Client) open(ctx context.Context, url string, api bool) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "cairo-cli")
	if api {
		req.Header.Set("Accept", "application/vnd.github+json")
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("GET %s: %w", url, ErrNotFound)
		}
		if resp.StatusCode == http.StatusForbidden && api {
			return nil, fmt.Errorf("GET %s: %s (GitHub's limit for unauthenticated calls? set GITHUB_TOKEN)", url, resp.Status)
		}
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

// ErrNotFound is the answer for what is not there.
var ErrNotFound = errors.New("not found")

// Small reads an asset of a release that is at most max bytes.
func (c *Client) Small(ctx context.Context, repo, tag, asset string, max int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	body, err := c.open(ctx, c.assetURL(repo, tag, asset), false)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	b, err := io.ReadAll(io.LimitReader(body, max+1))
	if err == nil && int64(len(b)) > max {
		err = fmt.Errorf("%s of %s %s: larger than %d bytes", asset, repo, tag, max)
	}
	return b, err
}

// Get reads the JSON of GitHub's API at path (repos/...) into v.
func (c *Client) Get(ctx context.Context, path string, v any) error {
	return c.getJSON(ctx, c.API+"/"+path, v)
}

// Timeout is the time a download may take.
const Timeout = 10 * time.Minute

// CallTimeout is the time a call to GitHub's API or a registry may take,
// and the read of a small file of a release (SHA256SUMS, the attestation):
// a peer that stalls ends the command with an error, not a wait.
var CallTimeout = time.Minute
