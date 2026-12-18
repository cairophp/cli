package lock

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFollowsNoPlantedLink(t *testing.T) {
	victim := filepath.Join(t.TempDir(), "bashrc")
	os.WriteFile(victim, []byte("mine"), 0o600)
	path := filepath.Join(t.TempDir(), Name)
	os.Symlink(victim, path+".tmp")
	if err := (&Lock{Cairo: "v0.18.0", PHP: "8.6"}).Write(path); err != nil {
		t.Log(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "mine" {
		t.Errorf("the planted link's target was written: now %d bytes", len(b))
	}
}
