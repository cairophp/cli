package extpin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/cairophp/cairo/phpext"
)

// PIE pins a Packagist package of the type php-ext: the newest version
// that constraint allows ("" for any) for the app's PHP, a stable one
// unless the constraint names a pre-release (6.4.0RC3), built with
// options. The pin is the commit and the hash of the files the source
// unpacks to, which the builder compares before it reads anything of it.
func (r *Resolver) PIE(ctx context.Context, pkg, constraint string, options []string) (phpext.Extension, error) {
	if err := errors.Join(phpext.CheckPackage(pkg), phpext.CheckOptions(options)); err != nil {
		return phpext.Extension{}, err
	}
	rels, err := r.packagist(ctx, pkg)
	if err != nil {
		return phpext.Extension{}, err
	}
	rel, err := r.choose(pkg, rels, constraint)
	if err != nil {
		return phpext.Extension{}, err
	}
	u, commit, err := r.sourceOf(ctx, rel)
	if err != nil {
		return phpext.Extension{}, fmt.Errorf("%s %s: %w", pkg, rel.Version, err)
	}
	f, err := r.fetch(ctx, u)
	if err != nil {
		return phpext.Extension{}, fmt.Errorf("%s %s: %w", pkg, rel.Version, err)
	}
	defer os.RemoveAll(f.work)
	e := phpext.Extension{Name: strings.ToLower(rel.Extension()), PIE: pkg, Version: rel.Version, Commit: commit, URL: u, Options: options}
	if e.Files, err = phpext.FilesHash(f.dir, f.files); err == nil {
		err = r.checkPIESource(e, f.dir, rel.Meta)
	}
	if err != nil {
		return phpext.Extension{}, fmt.Errorf("%s %s: %w", pkg, rel.Version, err)
	}
	return e, e.Check()
}

// checkPIESource checks the source as the builder will: its own
// composer.json, where it has one, before Packagist's copy, and the
// options against what the extension declares.
func (r *Resolver) checkPIESource(e phpext.Extension, dir string, meta phpext.Meta) error {
	own, err := phpext.ReadMeta(os.DirFS(dir))
	switch {
	case err == nil:
		if err := r.check(own); err != nil {
			return err
		}
		if !strings.EqualFold(own.Extension(), e.Name) {
			return fmt.Errorf("its source names the extension %s, and Packagist %s", own.Extension(), e.Name)
		}
		meta = own
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	name, err := checkSource(os.DirFS(dir), e.Version, e.Options, &meta)
	if err == nil && name != e.Name {
		err = fmt.Errorf("its config.m4 makes the extension %s, not %s", name, e.Name)
	}
	return err
}

// check is meta.Check for the lock's PHP, whose patch the builder knows:
// a package that takes its first patch or a last one is taken.
func (r *Resolver) check(meta phpext.Meta) error {
	err := meta.Check(r.php[0])
	if err != nil && meta.Check(r.php[1]) == nil {
		return nil
	}
	return err
}

// preReleaseRE is a version with a stability in a constraint: 6.4.0RC3,
// ^2.0.0-beta1.
var preReleaseRE = regexp.MustCompile(`(?i)[0-9][._-]?(alpha|beta|rc|a|b)[0-9.]*\b`)

// choose is the newest version of rels that constraint allows and that
// can be built for the app's PHP.
func (r *Resolver) choose(pkg string, rels []release, constraint string) (release, error) {
	var allow func(phpext.Version) bool
	if constraint != "" {
		c, err := phpext.ParseConstraint(constraint)
		if err != nil {
			return release{}, err
		}
		allow = c.Allows
	}
	pre := preReleaseRE.MatchString(constraint)
	type candidate struct {
		v   phpext.Version
		rel release
	}
	var list []candidate
	skipped := ""
	for _, rel := range rels {
		v, err := phpext.ParseVersion(rel.Version)
		if err != nil || (allow != nil && !allow(v)) {
			continue
		}
		if !v.Stable() && !pre {
			if skipped == "" {
				skipped = rel.Version
			}
			continue
		}
		list = append(list, candidate{v, rel})
	}
	slices.SortFunc(list, func(a, b candidate) int { return b.v.Compare(a.v) })
	var first error
	for _, c := range list {
		err := r.check(c.rel.Meta)
		if err == nil {
			return c.rel, nil
		}
		if first == nil {
			first = fmt.Errorf("%s %s: %w", pkg, c.rel.Version, err)
		}
	}
	switch {
	case first != nil:
		return release{}, first
	case skipped != "":
		return release{}, fmt.Errorf("%s has no stable version that %q allows; a pre-release is taken where the version names one: --version %s", pkg, constraint, skipped)
	}
	return release{}, fmt.Errorf("%s has no version that %q allows", pkg, constraint)
}

// sourceOf is where the source of rel is, by the download methods of its
// php-ext in PIE's order: Composer's archive of the commit, or an archive
// of the source that the release has. A package that ships binaries alone
// has none that Cairo builds.
func (r *Resolver) sourceOf(ctx context.Context, rel release) (u, commit string, err error) {
	errs := []error{}
	for _, method := range rel.Methods() {
		switch method {
		case phpext.ComposerDefault:
			if phpext.CheckURL(rel.Dist.URL) == nil && commitRE.MatchString(rel.Dist.Reference) {
				return rel.Dist.URL, rel.Dist.Reference, nil
			}
			errs = append(errs, fmt.Errorf("Packagist has no archive of its commit on a source host (%q)", rel.Dist.URL))
		case phpext.PrePackagedSource:
			u, err := r.releaseAsset(ctx, rel)
			if err == nil && !commitRE.MatchString(rel.Source.Reference) {
				err = fmt.Errorf("Packagist names no commit of it (%q)", rel.Source.Reference)
			}
			if err == nil {
				return u, rel.Source.Reference, nil
			}
			errs = append(errs, err)
		}
	}
	return "", "", fmt.Errorf("no source that Cairo builds (download-url-method %v): %w", rel.Methods(), errors.Join(errs...))
}

var (
	commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)
	githubRE = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?$`)
)

// releaseAsset is the archive of the source that the GitHub release of rel
// has, named as PIE looks for one.
func (r *Resolver) releaseAsset(ctx context.Context, rel release) (string, error) {
	m := githubRE.FindStringSubmatch(rel.Source.URL)
	if m == nil {
		return "", fmt.Errorf("its repository %q is not one of GitHub's, where PIE looks for a release's source", rel.Source.URL)
	}
	var body struct {
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	u := "https://api.github.com/repos/" + m[1] + "/releases/tags/" + url.PathEscape(rel.Version)
	if err := get(ctx, r.meta, u, 4<<20, func(b io.Reader) error { return json.NewDecoder(b).Decode(&body) }); err != nil {
		return "", fmt.Errorf("the release %s of %s: %w", rel.Version, m[1], err)
	}
	ext, v := rel.Extension(), rel.Version
	names := []string{strings.ToLower("php_" + ext + "-" + v + "-src.tgz"), strings.ToLower("php_" + ext + "-" + v + "-src.zip"), ext + "-" + v + ".tgz"}
	for _, name := range names {
		for _, a := range body.Assets {
			if a.Name == name && phpext.CheckURL(a.URL) == nil {
				return a.URL, nil
			}
		}
	}
	return "", fmt.Errorf("the release %s of %s has none of %s", rel.Version, m[1], strings.Join(names, ", "))
}
