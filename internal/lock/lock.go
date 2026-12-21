// Package lock reads and writes cairo.lock: the exact Cairo release an app
// runs on, its PHP, and the SHA-256 of each file of it the CLI fetches, so
// that every machine of the app runs the same bytes.
package lock

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/cairophp/cairo/phpext"
	"golang.org/x/mod/semver"

	"github.com/cairophp/cli/internal/atomicfile"
	"github.com/cairophp/cli/internal/release"
)

// Name is the lock's file name, next to cairo.yml.
const Name = "cairo.lock"

// Oldest is Cairo's oldest release that the CLI runs: the first that reads
// cairo.yml, which the CLI hands the runtime.
const Oldest = "v0.18.0"

// TooOld is the error for a release of Cairo older than Oldest.
func TooOld(tag string) error {
	return fmt.Errorf("Cairo %s cannot read cairo.yml: the CLI runs Cairo %s and later", strings.TrimPrefix(tag, "v"), strings.TrimPrefix(Oldest, "v"))
}

// SkillsAsset is the release's archive of the skills for coding agents.
const SkillsAsset = "cairo-skills.tar.gz"

// Platforms are those a release has a runtime binary for.
var Platforms = []string{"linux-amd64", "linux-arm64"}

// Lock is the content of cairo.lock.
type Lock struct {
	Cairo  string           `json:"cairo"` // the release's tag: v0.18.0
	PHP    string           `json:"php"`   // 8.4
	Assets map[string]Asset `json:"assets"`
	Skills *Asset           `json:"skills,omitempty"` // none before Cairo 0.18
	Image  string           `json:"image"`            // the release's image of that PHP
	// The release's other images of that PHP by their digests, by kind
	// (ImageKinds), where the registry had them when the lock was made.
	Images map[string]string `json:"images,omitempty"`
	// Extensions are the pins of the PHP extensions of cairo.yml's build:,
	// in the order they are built (cairo ext add, cairo ext update): what
	// the builder compiles in, and reads of the lock alone.
	Extensions []phpext.Extension `json:"extensions,omitempty"`
}

// ImageKinds are the release's other images that a lock names: the native
// image and the two builders.
var ImageKinds = []string{"native", "builder", "builder-rust"}

// Asset is a file of the release and its SHA-256.
type Asset struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

// Read reads the lock at path; none is (nil, nil).
func Read(path string) (*Lock, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return Decode(path, data)
}

// Decode checks data as the lock at path.
func Decode(path string, data []byte) (*Lock, error) {
	var l Lock
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if l.Cairo == "" || l.PHP == "" || len(l.Assets) == 0 {
		return nil, fmt.Errorf("%s: no release in it; remove it and run cairo install", path)
	}
	if err := l.check(); err != nil {
		return nil, fmt.Errorf("%s: %w; remove it and run cairo install", path, err)
	}
	return &l, nil
}

var (
	phpRE    = regexp.MustCompile(`^8\.[0-9]{1,2}$`)
	sha256RE = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// check refuses a lock that is not one For makes: each of its values names
// a path in the store, a file of a release or an image, and a lock is a
// file in a repository that few read. Only what For writes passes, so no
// value leaves the store or the release, or reads as a flag or a line.
func (l *Lock) check() error {
	if !semver.IsValid(l.Cairo) || semver.Canonical(l.Cairo) != l.Cairo || !phpRE.MatchString(l.PHP) {
		return fmt.Errorf("cairo %q and php %q are not a release and a PHP version", l.Cairo, l.PHP)
	}
	if semver.Compare(l.Cairo, Oldest) < 0 {
		return TooOld(l.Cairo)
	}
	// An image of a release after Oldest is checked by the digest that its
	// attestation names, so the lock names it by its digest.
	attested := semver.Compare(l.Cairo, Oldest) > 0
	for platform, a := range l.Assets {
		if !slices.Contains(Platforms, platform) || a.Name != "cairo-php"+l.PHP+"-"+platform || !sha256RE.MatchString(a.SHA256) {
			return fmt.Errorf("the runtime of %s is not one of the release's", platform)
		}
	}
	if s := l.Skills; s != nil && (s.Name != SkillsAsset || !sha256RE.MatchString(s.SHA256)) {
		return errors.New("the skills are not the release's")
	}
	if !named(l.Image, Image(l.Cairo, l.PHP), attested) {
		return fmt.Errorf("the image %q is not the release's", l.Image)
	}
	for kind, image := range l.Images {
		if !slices.Contains(ImageKinds, kind) || !named(image, l.Tagged(kind), true) {
			return fmt.Errorf("the image %q is not the release's", image)
		}
	}
	// What the builder would refuse is refused here first, with the same
	// rules: a pin is a value that reaches the builder's commands.
	return phpext.CheckAll(l.Extensions)
}

// named says whether image is tagged, by its tag or by its tag and digest
// (only the latter where pinned).
func named(image, tagged string, pinned bool) bool {
	t, digest, has := strings.Cut(image, "@sha256:")
	return t == tagged && (has || !pinned) && (!has || sha256RE.MatchString(digest))
}

// Write writes the lock to path, whole or not at all.
func (l *Lock) Write(path string) error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, append(data, '\n'), 0o644)
}

// For makes the lock of release tag for PHP php from the release's sums.
func For(tag, php string, sums map[string]string) (*Lock, error) {
	l := &Lock{Cairo: tag, PHP: php, Assets: map[string]Asset{}, Image: Image(tag, php)}
	for _, p := range Platforms {
		name := "cairo-php" + php + "-" + p
		sum, ok := sums[name]
		if !ok {
			return nil, fmt.Errorf("Cairo %s has no runtime for PHP %s on %s (PHP versions of this release: %s)",
				tag, php, p, strings.Join(PHPs(sums), ", "))
		}
		l.Assets[p] = Asset{Name: name, SHA256: sum}
	}
	if sum, ok := sums[SkillsAsset]; ok {
		l.Skills = &Asset{Name: SkillsAsset, SHA256: sum}
	}
	return l, nil
}

// Image is the image of release tag for PHP php.
func Image(tag, php string) string {
	return "ghcr.io/cairophp/cairo:" + strings.TrimPrefix(tag, "v") + "-php" + php
}

// NativeImage is the image of the lock's release whose PHP loads extensions
// that the app adds (the official PHP image's, Debian).
func (l *Lock) NativeImage() string { return l.image("native") }

// BuilderImage is the image that builds the lock's release with an app's
// native functions in it; rust for one that has Rust.
func (l *Lock) BuilderImage(rust bool) string {
	if rust {
		return l.image("builder-rust")
	}
	return l.image("builder")
}

// image is the release's image of kind, by its digest where the lock has it.
func (l *Lock) image(kind string) string {
	if image, ok := l.Images[kind]; ok {
		return image
	}
	return l.Tagged(kind)
}

// Tagged is the tag of the release's image of kind.
func (l *Lock) Tagged(kind string) string {
	switch kind {
	case "native":
		return Image(l.Cairo, l.PHP) + "-trixie"
	case "builder-rust":
		return l.Tagged("builder") + "-rust"
	}
	return "ghcr.io/cairophp/cairo-builder:" + strings.TrimPrefix(l.Cairo, "v") + "-php" + l.PHP
}

// PHPs are the PHP versions a release has runtimes for, oldest first.
func PHPs(sums map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	for name := range sums {
		v, ok := strings.CutPrefix(name, "cairo-php")
		if !ok {
			continue
		}
		v, ok = strings.CutSuffix(v, "-linux-amd64")
		if ok && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && newerPHP(out[j-1], out[j]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// NewestPHP is the newest PHP a release has runtimes for.
func NewestPHP(sums map[string]string) (string, error) {
	phps := PHPs(sums)
	if len(phps) == 0 {
		return "", errors.New("the release has no runtime binary")
	}
	return phps[len(phps)-1], nil
}

func newerPHP(a, b string) bool {
	return release.Newer("v"+a+".0", "v"+b+".0")
}

// Path is where the lock of the app whose cairo.yml is at yml is.
func Path(yml string) string { return filepath.Join(filepath.Dir(yml), Name) }

// Follows says whether the lock is of what cairo.yml asks for: its PHP, and
// a release that its cairo version ("0.18", "0.18.1") names.
func (l *Lock) Follows(cairo, php string) bool {
	if php != "" && php != l.PHP {
		return false
	}
	if cairo == "" {
		return true
	}
	want := "v" + strings.TrimPrefix(cairo, "v")
	if strings.Count(want, ".") == 1 {
		return release.Minor(l.Cairo) == strings.TrimPrefix(want, "v")
	}
	return l.Cairo == want
}
