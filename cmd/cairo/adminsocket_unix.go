//go:build unix

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// checkSocket says whether path is a socket of this user's in a directory
// that the user alone may use (0700, no link), as the runtime's server
// makes it: a socket in a directory another user could write (the
// temporary directory's cairo-UID, made by someone first) may be theirs.
// cairophp/cairo's admin client does the same from v0.19.
func checkSocket(path string) error {
	dir := filepath.Dir(path)
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() || !mine(fi) || fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s: not a directory that this user alone may use (0700): its socket could be another user's", dir)
	}
	fi, err = os.Lstat(path)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSocket == 0 || !mine(fi) {
		return fmt.Errorf("%s: not a socket of this user's", path)
	}
	return nil
}

func mine(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
