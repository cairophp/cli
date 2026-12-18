package yamledit

import (
	"os"
	"path/filepath"
	"testing"
)

const src = `# the app

# The release.
cairo: "0.17" # pinned
php: "8.4"

limits:
  # a thread is replaced after this many
  max_requests: 100

http:
  - listen: :8080
`

func edit(t *testing.T, text string, change func(f *File) error) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cairo.yml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := change(f); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	return string(data)
}

func TestSetStringChangesItsLineAlone(t *testing.T) {
	got := edit(t, src, func(f *File) error { return f.SetString("cairo", "0.18") })
	want := `# the app

# The release.
cairo: "0.18" # pinned
php: "8.4"

limits:
  # a thread is replaced after this many
  max_requests: 100

http:
  - listen: :8080
`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestListsComeAndGo(t *testing.T) {
	added := edit(t, src, func(f *File) error { return f.SetList("build", "extensions", []string{"intl", "gd"}) })
	if want := src + "\nbuild:\n  extensions:\n    - intl\n    - gd\n"; added != want {
		t.Fatalf("got\n%s\nwant\n%s", added, want)
	}
	more := edit(t, added, func(f *File) error {
		if l := f.List("build", "extensions"); len(l) != 2 || l[1] != "gd" {
			t.Fatalf("List = %v", l)
		}
		return f.SetList("build", "pecl", []string{"redis"})
	})
	if want := src + "\nbuild:\n  extensions:\n    - intl\n    - gd\n  pecl:\n    - redis\n"; more != want {
		t.Fatalf("got\n%s\nwant\n%s", more, want)
	}
	gone := edit(t, more, func(f *File) error {
		if err := f.SetList("build", "extensions", nil); err != nil {
			return err
		}
		return f.SetList("build", "pecl", nil)
	})
	if gone != src {
		t.Fatalf("got\n%s\nwant\n%s", gone, src)
	}
}

func TestAnEntryInTheMiddle(t *testing.T) {
	text := "cairo: \"0.17\"\n\nbuild:\n  go:\n    - a@v1\n  # rust: ./rust\n\n# the servers\nhttp:\n  - listen: :8080\n"
	got := edit(t, text, func(f *File) error { return f.SetList("build", "pecl", []string{"redis"}) })
	// yaml.v3 writes a blank line after a comment that ends a list.
	want := "cairo: \"0.17\"\n\nbuild:\n  go:\n    - a@v1\n  # rust: ./rust\n\n  pecl:\n    - redis\n\n# the servers\nhttp:\n  - listen: :8080\n"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A list of mappings grows at its end and loses items by their place; the
// items around them stay as the file has them.
func TestMappingsComeAndGo(t *testing.T) {
	type pie struct {
		Package string   `yaml:"package"`
		Version string   `yaml:"version,omitempty"`
		Options []string `yaml:"options,omitempty,flow"`
	}
	text := "cairo: \"0.18\"\n\nbuild:\n  pie:\n    - package: a/b\n      version: ${B_VERSION}\n"
	added := edit(t, text, func(f *File) error {
		return f.Append("build", "pie", pie{Package: "phpredis/phpredis", Version: ">=6.3", Options: []string{"--enable-redis-zstd"}})
	})
	want := "cairo: \"0.18\"\n\nbuild:\n  pie:\n    - package: a/b\n      version: ${B_VERSION}\n" +
		"    - package: phpredis/phpredis\n      version: '>=6.3'\n      options: [--enable-redis-zstd]\n"
	if added != want {
		t.Fatalf("got\n%s\nwant\n%s", added, want)
	}
	first := edit(t, added, func(f *File) error { return f.Drop("build", "pie", func(i int) bool { return i == 1 }) })
	if first != text {
		t.Fatalf("got\n%s\nwant\n%s", first, text)
	}
	none := edit(t, first, func(f *File) error { return f.Drop("build", "pie", func(int) bool { return true }) })
	if none != "cairo: \"0.18\"\n" {
		t.Fatalf("got %q", none)
	}
	if _, err := Open(filepath.Join(t.TempDir(), "none.yml")); err == nil {
		t.Error("a file that is not there was opened")
	}
	path := filepath.Join(t.TempDir(), "cairo.yml")
	os.WriteFile(path, []byte("build:\n  pie: a/b\n"), 0o644)
	f, _ := Open(path)
	if err := f.Append("build", "pie", pie{Package: "c/d"}); err == nil {
		t.Error("a scalar was taken for a list")
	}
}
