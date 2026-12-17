package main

import (
	"runtime/debug"
	"testing"
)

func TestBuiltVersion(t *testing.T) {
	module := func(v string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Path: "github.com/cairophp/cli", Version: v}}
	}
	for _, c := range []struct {
		name, set string
		info      *debug.BuildInfo
		want      string
	}{
		{"release build", "v0.1.1", module("(devel)"), "v0.1.1"},
		{"release build wins", "v0.1.1", module("v0.1.0"), "v0.1.1"},
		{"go install of a tag", "dev", module("v0.1.1"), "v0.1.1"},
		{"go install of a commit", "dev", module("v0.1.2-0.20261217210000-abcdef123456"), "v0.1.2-0.20261217210000-abcdef123456"},
		{"go build in a checkout", "dev", module("v0.0.0-20261217202812-e18ede9ccf86+dirty"), "v0.0.0-20261217202812-e18ede9ccf86+dirty"},
		{"go build without VCS stamps", "dev", module("(devel)"), "dev"},
		{"no build info", "dev", nil, "dev"},
	} {
		if got := builtVersion(c.set, c.info); got != c.want {
			t.Errorf("%s: builtVersion(%q) = %q, want %q", c.name, c.set, got, c.want)
		}
	}
}
