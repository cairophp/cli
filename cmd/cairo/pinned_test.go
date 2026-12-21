package main

import (
	"strings"
	"testing"

	"github.com/cairophp/cli/internal/lock"
)

// A lock of 0.18.0 that names its images by their tag alone runs them by
// the digests they were published with; a digest the lock names is left
// for the check, and a release after 0.18.0 is left as it is.
func TestPinImages(t *testing.T) {
	l := &lock.Lock{Cairo: "v0.18.0", PHP: "8.4", Image: lock.Image("v0.18.0", "8.4")}
	if err := pinImages(l); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(l.Image, "ghcr.io/cairophp/cairo:0.18.0-php8.4@sha256:237119e3") ||
		!strings.HasPrefix(l.Images["native"], "ghcr.io/cairophp/cairo:0.18.0-php8.4-trixie@sha256:be1701e4") ||
		!strings.HasPrefix(l.Images["builder"], "ghcr.io/cairophp/cairo-builder:0.18.0-php8.4@sha256:7bfbb44b") ||
		!strings.HasPrefix(l.Images["builder-rust"], "ghcr.io/cairophp/cairo-builder:0.18.0-php8.4-rust@sha256:ae0dc266") {
		t.Errorf("pinned: %s %v", l.Image, l.Images)
	}
	other := lock.Image("v0.18.0", "8.4") + "@sha256:" + strings.Repeat("ab", 32)
	l = &lock.Lock{Cairo: "v0.18.0", PHP: "8.4", Image: other}
	if err := pinImages(l); err != nil || l.Image != other {
		t.Errorf("a digest of the lock's: %s, %v", l.Image, err)
	}
	l = &lock.Lock{Cairo: "v0.18.0", PHP: "8.2", Image: lock.Image("v0.18.0", "8.2")}
	if err := pinImages(l); err == nil {
		t.Error("an image of 0.18.0 with no pin was taken")
	}
	l = &lock.Lock{Cairo: "v0.19.0", PHP: "8.4", Image: lock.Image("v0.19.0", "8.4")}
	if err := pinImages(l); err != nil || l.Image != lock.Image("v0.19.0", "8.4") || l.Images != nil {
		t.Errorf("a later release: %s %v, %v", l.Image, l.Images, err)
	}
}
