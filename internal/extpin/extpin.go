// Package extpin pins the PHP extensions of cairo.yml's build: in
// cairo.lock (cairo ext add, cairo ext update). It finds the version that a
// name or a constraint means, fetches the source once, checks it as the
// builder will, and returns what pins it: the SHA-256 of a PECL archive, the
// commit and the hash of the files of a PIE package. Nothing it fetches is
// run, and the build reads the pins alone.
package extpin

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/cairophp/cairo/phpext"
)

// Resolver pins extensions for one app and its PHP.
type Resolver struct {
	php [2]phpext.Version // the lock's PHP at its first and a last patch
	app string            // the app's directory, which a folder is in
	// sources fetches what is pinned (phpext's rules: HTTPS, the source
	// hosts alone); meta reads Packagist's, PECL's and GitHub's metadata.
	sources, meta *http.Client
}

// New is a resolver for the app in dir, which runs on PHP php (8.4).
func New(php, dir string) (*Resolver, error) {
	first, err1 := phpext.ParseVersion(php + ".0")
	last, err2 := phpext.ParseVersion(php + ".999")
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	sources := phpext.Client()
	sources.Transport = mirrored{http.DefaultTransport}
	return &Resolver{php: [2]phpext.Version{first, last}, app: dir, sources: sources, meta: metaClient()}, nil
}

// metaClient reads metadata: HTTPS, its redirects as well.
func metaClient() *http.Client {
	return &http.Client{
		Timeout:   time.Minute,
		Transport: mirrored{http.DefaultTransport},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || req.URL.Scheme != "https" {
				return errors.New("a redirect that is not to HTTPS, or the sixth")
			}
			return nil
		},
	}
}

// Own pins one of PHP's own extensions, whose source the builder has.
func Own(name string) (phpext.Extension, error) {
	e := phpext.Extension{Name: strings.ToLower(name)}
	return e, e.Check()
}

// Folder pins the extension in the folder rel of the app's (ext/billing):
// its module's name, from its config.m4, and options its m4 files declare.
// The folder is read through an os.Root of the app's, as the builder copies
// it: a link does not lead out of it.
func (r *Resolver) Folder(rel string, options []string) (phpext.Extension, error) {
	if err := errors.Join(phpext.CheckPath(rel), phpext.CheckOptions(options)); err != nil {
		return phpext.Extension{}, err
	}
	app, err := os.OpenRoot(r.app)
	if err != nil {
		return phpext.Extension{}, err
	}
	defer app.Close()
	dir, err := app.OpenRoot(filepath.FromSlash(rel))
	if err != nil {
		return phpext.Extension{}, fmt.Errorf("the folder %s: %w", rel, err)
	}
	defer dir.Close()
	name, err := checkSource(dir.FS(), "", options, nil)
	if err != nil {
		return phpext.Extension{}, fmt.Errorf("the folder %s: %w", rel, err)
	}
	e := phpext.Extension{Name: name, Path: rel, Options: options}
	return e, e.Check()
}

// checkSource finds the directory of a source that phpize runs in, as the
// builder does, and the name of the module that its config.m4 makes, and
// refuses an option that the extension does not declare (in its m4 files
// and, for a PIE package, in meta).
func checkSource(root fs.FS, version string, options []string, meta *phpext.Meta) (string, error) {
	dir, err := phpext.SourceDir(root, version)
	if err != nil {
		return "", err
	}
	src, err := fs.Sub(root, dir)
	if err != nil {
		return "", err
	}
	declared, err := phpext.DeclaredOptions(src)
	if err != nil {
		return "", err
	}
	if err := phpext.CheckDeclared(options, declared, meta); err != nil {
		return "", err
	}
	return moduleOf(src)
}

// newExtensionRE is the module that a config.m4 makes:
// PHP_NEW_EXTENSION(billing, ...) or PHP_NEW_EXTENSION([billing], ...).
var newExtensionRE = regexp.MustCompile(`PHP_NEW_EXTENSION\(\s*\[?\s*([A-Za-z][A-Za-z0-9_]*)`)

func moduleOf(src fs.FS) (string, error) {
	for _, name := range []string{"config.m4", "config0.m4", "config9.m4"} {
		data, err := fs.ReadFile(src, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if len(data) > 1<<20 {
			return "", fmt.Errorf("%s is past 1 MiB", name)
		}
		if m := newExtensionRE.FindSubmatch(data); m != nil {
			return strings.ToLower(string(m[1])), nil
		}
	}
	return "", errors.New("its config.m4 makes no extension (PHP_NEW_EXTENSION)")
}

// fetched is a source that was downloaded and unpacked into a folder of
// its own.
type fetched struct {
	work  string   // remove when done
	dir   string   // the files
	files []string // as Unpack wrote them
	sum   string   // the archive's SHA-256
}

// fetch downloads u and unpacks it, as the builder does.
func (r *Resolver) fetch(ctx context.Context, u string) (*fetched, error) {
	work, err := os.MkdirTemp("", "cairo-pin-")
	if err != nil {
		return nil, err
	}
	f := &fetched{work: work, dir: filepath.Join(work, "src")}
	archive := filepath.Join(work, "archive")
	if f.sum, err = phpext.Fetch(ctx, r.sources, u, archive); err == nil {
		if err = os.Mkdir(f.dir, 0o755); err == nil {
			f.files, err = phpext.Unpack(archive, f.dir, phpext.DefaultLimits)
		}
	}
	if err != nil {
		os.RemoveAll(work)
		return nil, err
	}
	return f, nil
}

// Advisories are the known vulnerabilities, by Packagist, of the PIE
// packages among pins, by the tagged versions of their pinned commits, and
// the lines to write of a pin whose version is another commit's or whose
// commit is no tagged version (phpext.AdvisoriesOf, as the builder has
// them).
func Advisories(ctx context.Context, pins []phpext.Extension) ([]phpext.Advisory, []string, error) {
	return phpext.AdvisoriesOf(ctx, metaClient(), phpext.AdvisoriesURL, phpext.PackagistURL, pins)
}
