package atomicfile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A link at the name the old writes used is not followed, and the file
// keeps its mode.
func TestWriteFollowsNoPlantedLinkAndKeepsTheMode(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "bashrc")
	if err := os.WriteFile(victim, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "cairo.lock")
	if err := os.WriteFile(path, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, path+".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "mine" {
		t.Errorf("the linked file is now %q", b)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" {
		t.Errorf("the file is %q", b)
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, want the file's 0640", info.Mode().Perm())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 { // the file and the planted link
		t.Errorf("left behind: %v", entries)
	}
}
