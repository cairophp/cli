package lock

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A lock that For did not make is refused when it is read: a value of it
// names a path, a file of a release or an image, and a lock is a file of
// a repository that few read.
func TestReadRefusesALockForDidNotMake(t *testing.T) {
	good, _ := For("v0.18.0", "8.4", sums)
	for name, change := range map[string]func(l *Lock){
		"a path for a version":    func(l *Lock) { l.Cairo = "../../../../tmp/x" },
		"a version not canonical": func(l *Lock) { l.Cairo = "v0.18" },
		"another PHP":             func(l *Lock) { l.PHP = "X" },
		"another asset":           func(l *Lock) { l.Assets["linux-amd64"] = Asset{Name: "../evil", SHA256: sum("1")} },
		"another platform":        func(l *Lock) { l.Assets["darwin-amd64"] = Asset{Name: "cairo-php8.4-darwin-amd64", SHA256: sum("1")} },
		"no sum":                  func(l *Lock) { l.Assets["linux-amd64"] = Asset{Name: "cairo-php8.4-linux-amd64", SHA256: "00"} },
		"other skills":            func(l *Lock) { l.Skills = &Asset{Name: "../x.tar.gz", SHA256: sum("7")} },
		"a flag for an image":     func(l *Lock) { l.Image = "--privileged" },
		"a line in the image":     func(l *Lock) { l.Image = Image(l.Cairo, l.PHP) + "\nRUN id" },
		"another image":           func(l *Lock) { l.Image = "evil/cairo:0.18.0-php8.4" },
	} {
		l := *good
		l.Assets = map[string]Asset{}
		for k, v := range good.Assets {
			l.Assets[k] = v
		}
		change(&l)
		path := filepath.Join(t.TempDir(), Name)
		if err := l.Write(path); err != nil {
			t.Fatal(err)
		}
		if got, err := Read(path); err == nil {
			t.Errorf("%s: read %+v", name, got)
		}
	}
	pinned := *good
	pinned.Image += "@sha256:" + sum("a")
	path := filepath.Join(t.TempDir(), Name)
	pinned.Write(path)
	if _, err := Read(path); err != nil {
		t.Errorf("the release's image by its digest: %v", err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "@sha256:") {
		t.Error("the digest was not written")
	}
}
