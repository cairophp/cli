package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/cairophp/cairo/config"
	"github.com/cairophp/cairo/phpext"

	"github.com/cairophp/cli/internal/lock"
)

// The app's own runtime, which cairo build makes, is kept in .cairo: a
// binary with its native functions in it, or an image with its extensions.
const (
	stateDir   = ".cairo"
	builtFile  = "build.json"
	builtBin   = "bin/cairo-runtime"
	kindBinary = "binary"
	kindImage  = "image"
)

// built is .cairo/build.json: what cairo build made, and from what.
type built struct {
	Kind   string `json:"kind"`            // binary or image
	Image  string `json:"image,omitempty"` // for an image
	Inputs string `json:"inputs"`          // inputsOf when it was built
	Cairo  string `json:"cairo"`           // the release it was built on
	PHP    string `json:"php"`
}

func (p *project) statePath(name string) string {
	return filepath.Join(p.dir, stateDir, filepath.FromSlash(name))
}

// readBuilt is the app's own runtime, or nil when cairo build made none.
func (p *project) readBuilt() (*built, error) {
	data, err := os.ReadFile(p.statePath(builtFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var b built
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	// What cairo build writes, and nothing else: the image is run and
	// built FROM.
	if (b.Kind != kindBinary && b.Kind != kindImage) || (b.Kind == kindImage && !appImageRE.MatchString(b.Image)) {
		return nil, fmt.Errorf("%s: not what cairo build writes; remove it and run cairo build", p.statePath(builtFile))
	}
	return &b, nil
}

// appImageRE is the name cairo build gives the app's image (buildImage).
var appImageRE = regexp.MustCompile(`^cairo-app-[a-z0-9][a-z0-9_.-]*:[0-9a-f]{12}$`)

func (p *project) writeBuilt(b *built) error {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.statePath(""), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p.statePath(builtFile), append(data, '\n'), 0o644)
}

// needsBuild says whether cairo.yml asks for an own runtime.
func needsBuild(b config.Build) bool {
	return len(b.Extensions) > 0 || len(b.PECL) > 0 || len(b.PIE) > 0 || len(b.Folders) > 0 || len(b.Go) > 0 || b.Rust != ""
}

// inputsOf is what an own runtime is made of: when it changes, the
// runtime is built again. A pin that cairo ext update moved is a change.
func inputsOf(l *lock.Lock, b config.Build) string {
	data, _ := json.Marshal(struct {
		Cairo, PHP string
		Build      config.Build
		Pins       []phpext.Extension
	}{l.Cairo, l.PHP, b, l.Extensions})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
