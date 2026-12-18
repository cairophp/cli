package lock

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func sum(d string) string { return strings.Repeat(d, 64) }

var sums = map[string]string{
	"cairo-php8.4-linux-amd64":  sum("1"),
	"cairo-php8.4-linux-arm64":  sum("2"),
	"cairo-php8.10-linux-amd64": sum("3"),
	"cairo-php8.10-linux-arm64": sum("4"),
	"cairo-php8.9-linux-amd64":  sum("5"),
	"cairo-linux-amd64":         sum("6"),
	SkillsAsset:                 sum("7"),
}

func TestPHPsInVersionOrder(t *testing.T) {
	if got := PHPs(sums); !slices.Equal(got, []string{"8.4", "8.9", "8.10"}) {
		t.Fatalf("PHPs = %v", got)
	}
	if got, _ := NewestPHP(sums); got != "8.10" {
		t.Fatalf("NewestPHP = %s", got)
	}
}

func TestForNamesEveryPlatform(t *testing.T) {
	l, err := For("v0.18.0", "8.4", sums)
	if err != nil {
		t.Fatal(err)
	}
	if l.Assets["linux-arm64"].SHA256 != sum("2") || l.Skills.SHA256 != sum("7") || l.Image != "ghcr.io/cairophp/cairo:0.18.0-php8.4" {
		t.Fatalf("lock = %+v", l)
	}
	if l.NativeImage() != "ghcr.io/cairophp/cairo:0.18.0-php8.4-trixie" || l.BuilderImage(true) != "ghcr.io/cairophp/cairo-builder:0.18.0-php8.4-rust" {
		t.Fatalf("images %s, %s", l.NativeImage(), l.BuilderImage(true))
	}
	if _, err := For("v0.18.0", "8.9", sums); err == nil {
		t.Fatal("a PHP with no arm64 runtime was locked")
	}
}

func TestReadWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), Name)
	if l, err := Read(path); l != nil || err != nil {
		t.Fatalf("no lock read as %v, %v", l, err)
	}
	l, _ := For("v0.18.0", "8.4", sums)
	if err := l.Write(path); err != nil {
		t.Fatal(err)
	}
	got, err := Read(path)
	if err != nil || got.Cairo != "v0.18.0" || got.Assets["linux-amd64"].Name != "cairo-php8.4-linux-amd64" {
		t.Fatalf("read %+v, %v", got, err)
	}
}

func TestFollows(t *testing.T) {
	l := &Lock{Cairo: "v0.18.1", PHP: "8.4"}
	for _, tc := range []struct {
		cairo, php string
		want       bool
	}{
		{"", "", true}, {"0.18", "8.4", true}, {"0.18.1", "", true}, {"v0.18.1", "8.4", true},
		{"0.18.0", "", false}, {"0.19", "", false}, {"0.18", "8.5", false},
	} {
		if got := l.Follows(tc.cairo, tc.php); got != tc.want {
			t.Errorf("Follows(%q, %q) = %v", tc.cairo, tc.php, got)
		}
	}
}
