package extpin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/cairophp/cairo/phpext"
)

// PECL pins a package of pecl.php.net named as cairo.yml has it: its name,
// for its newest stable release, or name-version. The pin is the SHA-256
// of its archive, which the builder compares before it reads anything of
// it, and the name of the module it provides.
func (r *Resolver) PECL(ctx context.Context, spec string) (phpext.Extension, error) {
	if err := phpext.CheckPECL(spec); err != nil {
		return phpext.Extension{}, err
	}
	name, version, _ := strings.Cut(spec, "-")
	if version == "" {
		v, err := r.peclStable(ctx, name)
		if err != nil {
			return phpext.Extension{}, err
		}
		version = v
	}
	pkg := name + "-" + version
	f, err := r.fetch(ctx, phpext.PECLURL(pkg))
	if err != nil {
		return phpext.Extension{}, fmt.Errorf("PECL %s: %w", pkg, err)
	}
	defer os.RemoveAll(f.work)
	module, err := peclModule(f.dir, name)
	if err == nil {
		_, err = checkSource(os.DirFS(f.dir), version, nil, nil)
	}
	if err != nil {
		return phpext.Extension{}, fmt.Errorf("PECL %s: %w", pkg, err)
	}
	e := phpext.Extension{Name: module, PECL: pkg, SHA256: f.sum}
	return e, e.Check()
}

// peclStable is the newest stable release of a PECL package, from PECL's
// REST interface.
func (r *Resolver) peclStable(ctx context.Context, name string) (string, error) {
	var buf bytes.Buffer
	u := "https://pecl.php.net/rest/r/" + strings.ToLower(name) + "/stable.txt"
	err := get(ctx, r.meta, u, 64, func(body io.Reader) error {
		_, err := buf.ReadFrom(body)
		return err
	})
	if errors.Is(err, errNotFound) {
		return "", fmt.Errorf("PECL has no package %s with a stable release", name)
	}
	if err != nil {
		return "", err
	}
	version := strings.TrimSpace(buf.String())
	if phpext.CheckPECL(name+"-"+version) != nil {
		return "", fmt.Errorf("PECL names %q as the stable release of %s, which is no version", version, name)
	}
	return version, nil
}

// providesRE is the module a PECL package provides, in its package.xml.
var providesRE = regexp.MustCompile(`<providesextension>\s*([A-Za-z][A-Za-z0-9_]*)\s*</providesextension>`)

// peclModule is the module the package in dir provides, by its package.xml
// (the package's name where it says none), and refuses a Zend extension
// (zendextsrcrelease: Xdebug's), which the builder refuses as well.
func peclModule(dir, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "package.xml"))
	if err != nil {
		return "", fmt.Errorf("its package.xml: %w", err)
	}
	if len(data) > 1<<20 {
		data = data[:1<<20]
	}
	if bytes.Contains(data, []byte("<zendextsrcrelease")) {
		return "", errors.New("it is a Zend extension, which Cairo's static binary does not build in: " +
			"the Debian image and the glibc binary load it as a file")
	}
	if m := providesRE.FindSubmatch(data); m != nil {
		return strings.ToLower(string(m[1])), nil
	}
	return strings.ToLower(name), nil
}

var errNotFound = errors.New("not found")

// get reads u with client, at most max bytes of it, and gives the body to
// read; a 404 is errNotFound.
func get(ctx context.Context, client *http.Client, u string, max int64, read func(io.Reader) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "cairo-cli")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return read(io.LimitReader(resp.Body, max))
	case http.StatusNotFound:
		return fmt.Errorf("%s: %w", u, errNotFound)
	}
	return fmt.Errorf("%s: %s", u, resp.Status)
}
