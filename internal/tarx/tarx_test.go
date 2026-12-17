package tarx

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

type entry struct {
	name, body string
	kind       byte
	link       string
}

func archive(t *testing.T, entries ...entry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "skills.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.kind, Mode: 0o644, Size: int64(len(e.body)), Linkname: e.link}
		if e.kind != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(e.body))
	}
	tw.Close()
	gz.Close()
	f.Close()
	return path
}

func TestSkillsUnpacksTheChosenOnes(t *testing.T) {
	file := archive(t,
		entry{name: "./", kind: tar.TypeDir},
		entry{name: "./cairo/", kind: tar.TypeDir},
		entry{name: "./cairo/SKILL.md", body: "cairo", kind: tar.TypeReg},
		entry{name: "./cairo/references/config.md", body: "config", kind: tar.TypeReg},
		entry{name: "./cairo-laravel/SKILL.md", body: "laravel", kind: tar.TypeReg},
		entry{name: "./cairo-symfony/SKILL.md", body: "symfony", kind: tar.TypeReg},
	)
	dir := t.TempDir()
	mine := filepath.Join(dir, ".claude", "skills", "mine", "SKILL.md")
	os.MkdirAll(filepath.Dir(mine), 0o755)
	os.WriteFile(mine, []byte("mine"), 0o644)
	written, err := Skills(file, []string{"cairo", "cairo-laravel"}, []string{filepath.Join(dir, ".claude", "skills")})
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 2 {
		t.Fatalf("written = %v", written)
	}
	for path, want := range map[string]string{"cairo/references/config.md": "config", "cairo-laravel/SKILL.md": "laravel", "mine/SKILL.md": "mine"} {
		if got, _ := os.ReadFile(filepath.Join(dir, ".claude", "skills", path)); string(got) != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "cairo-symfony")); !os.IsNotExist(err) {
		t.Error("a skill that was not asked for was written")
	}
}

func TestSkillsRefusesWhatLeavesItsDirectory(t *testing.T) {
	for name, e := range map[string]entry{
		"climbs out":  {name: "cairo/../../evil", body: "x", kind: tar.TypeReg},
		"absolute":    {name: "/etc/evil", body: "x", kind: tar.TypeReg},
		"a link":      {name: "cairo/link", kind: tar.TypeSymlink, link: "/etc/passwd"},
		"a backslash": {name: `cairo\..\evil`, body: "x", kind: tar.TypeReg},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			_, err := Skills(archive(t, e), []string{"cairo"}, []string{filepath.Join(dir, "skills")})
			if err == nil {
				t.Fatal("unpacked")
			}
			if _, err := os.Stat(filepath.Join(dir, "evil")); !os.IsNotExist(err) {
				t.Fatal("a file was written outside the directory")
			}
		})
	}
}

func TestSkillsKeepsALinkOutOfTheWay(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	skills := filepath.Join(dir, "skills")
	os.MkdirAll(skills, 0o755)
	// A skills directory whose cairo is a link to elsewhere: os.Root does not follow it out.
	if err := os.Symlink(outside, filepath.Join(skills, "cairo")); err != nil {
		t.Skip(err)
	}
	_, err := Skills(archive(t, entry{name: "cairo/SKILL.md", body: "x", kind: tar.TypeReg}), []string{"cairo"}, []string{skills})
	if err == nil {
		t.Fatal("wrote through a link that leaves the directory")
	}
	if _, err := os.Stat(filepath.Join(outside, "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("a file was written outside the directory")
	}
}
