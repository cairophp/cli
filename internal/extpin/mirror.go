package extpin

import (
	"net/http"
	"net/url"
	"os"
	"strings"
)

// mirrors are the hosts that the variables name a stand-in for: the tests
// serve Packagist, PECL and GitHub themselves, and no test reaches the
// network. A request keeps its URL, which every check reads, and goes to
// the stand-in.
var mirrors = map[string]string{
	"repo.packagist.org": "CAIRO_PACKAGIST_URL",
	"packagist.org":      "CAIRO_PACKAGIST_URL",
	"pecl.php.net":       "CAIRO_PECL_URL",
	"api.github.com":     "CAIRO_GITHUB_API",
	"github.com":         "CAIRO_GITHUB_URL",
}

type mirrored struct{ next http.RoundTripper }

func (m mirrored) RoundTrip(req *http.Request) (*http.Response, error) {
	env, ok := mirrors[req.URL.Host]
	if !ok || os.Getenv(env) == "" {
		return m.next.RoundTrip(req)
	}
	base, err := url.Parse(os.Getenv(env))
	if err != nil {
		return nil, err
	}
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host, req.Host = base.Scheme, base.Host, ""
	req.URL.Path, req.URL.RawPath = strings.TrimRight(base.Path, "/")+req.URL.Path, ""
	return m.next.RoundTrip(req)
}
