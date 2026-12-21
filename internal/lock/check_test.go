package lock

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cairophp/cairo/phpext"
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
		"another native image":    func(l *Lock) { l.Images = map[string]string{"native": "evil/x:1@sha256:" + sum("a")} },
		"a builder by its tag":    func(l *Lock) { l.Images = map[string]string{"builder": l.Tagged("builder")} },
		"a builder for another": func(l *Lock) {
			l.Images = map[string]string{"builder": l.Tagged("builder-rust") + "@sha256:" + sum("a")}
		},
		"another kind of image":  func(l *Lock) { l.Images = map[string]string{"base": l.Tagged("native") + "@sha256:" + sum("a")} },
		"a PECL package by name": func(l *Lock) { l.Extensions = []phpext.Extension{{Name: "apcu", PECL: "apcu", SHA256: sum("a")}} },
		"an option for a shell":  func(l *Lock) { l.Extensions = []phpext.Extension{{Name: "soap", Options: []string{"--with-x=$(id)"}}} },
		"a folder outside":       func(l *Lock) { l.Extensions = []phpext.Extension{{Name: "hello", Path: "../hello"}} },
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
	pinned.Extensions = []phpext.Extension{{Name: "shmop"}, {Name: "apcu", PECL: "apcu-5.1.28", SHA256: sum("c")}}
	pinned.Image += "@sha256:" + sum("a")
	pinned.Images = map[string]string{"native": pinned.Tagged("native") + "@sha256:" + sum("b")}
	path := filepath.Join(t.TempDir(), Name)
	pinned.Write(path)
	if _, err := Read(path); err != nil {
		t.Errorf("the release's image by its digest: %v", err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "@sha256:") {
		t.Error("the digest was not written")
	}
	if got, _ := Read(path); got.NativeImage() != pinned.Images["native"] || got.BuilderImage(false) != got.Tagged("builder") {
		t.Errorf("native %s, builder %s", got.NativeImage(), got.BuilderImage(false))
	}
	if got, _ := Read(path); len(got.Extensions) != 2 || got.Extensions[1].PECL != "apcu-5.1.28" {
		t.Errorf("extensions %+v", got.Extensions)
	}
}

// A lock of a release older than the CLI runs is refused, and one of a
// release after 0.18.0 names its image by its digest: the one its
// attestation is checked by.
func TestReadTakesReleasesFromOldestAndImagesByDigestAfterIt(t *testing.T) {
	for _, c := range []struct {
		tag, image string
		refused    string
	}{
		{"v0.17.0", "", "Cairo 0.17.0 cannot read cairo.yml: the CLI runs Cairo 0.18.0 and later"},
		{"v0.18.0", "", ""},
		{"v0.18.0", "@sha256:" + sum("a"), ""},
		{"v0.18.1", "", "is not the release's"},
		{"v0.18.1", "@sha256:" + sum("a"), ""},
	} {
		l, _ := For(c.tag, "8.4", sums)
		l.Image += c.image
		path := filepath.Join(t.TempDir(), Name)
		if err := l.Write(path); err != nil {
			t.Fatal(err)
		}
		_, err := Read(path)
		if (err != nil) != (c.refused != "") || err != nil && !strings.Contains(err.Error(), c.refused) {
			t.Errorf("%s, image %q: %v; want %q", c.tag, c.image, err, c.refused)
		}
	}
}
