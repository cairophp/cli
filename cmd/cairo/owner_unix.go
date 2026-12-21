//go:build unix

package main

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// trusted says whether info is of a file or directory that this user or
// root owns. As git refuses a repository that another user owns
// (safe.directory), the CLI takes no cairo.yml, cairo.lock or directory of
// another user's for the app's: either picks the runtime it runs, and its
// php.ini.
func trusted(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && (int(st.Uid) == os.Getuid() || st.Uid == 0)
}

// trustedDir says whether the walk up may look in the directory of info:
// one of this user's, or one of root's that only root may write.
func trustedDir(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && (int(st.Uid) == os.Getuid() || st.Uid == 0 && info.Mode().Perm()&0o022 == 0)
}

// sharedDir says whether the directory of info is root's and others may
// write it: where the walk stops and says why.
func sharedDir(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0 && int(st.Uid) != os.Getuid() && info.Mode().Perm()&0o022 != 0
}

// openOwn opens the file at path when it is a file of this user's or
// root's: a link to it only of theirs, and the owner and the kind read
// from the file that was opened, so the file checked is the file read. A
// FIFO is opened without waiting for a writer, and refused.
func openOwn(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&fs.ModeSymlink != 0 && !trusted(info) {
		return nil, fmt.Errorf("%s belongs to another user: the CLI does not use it", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if info, err = f.Stat(); err == nil {
		switch {
		case !info.Mode().IsRegular():
			err = fmt.Errorf("%s is not a file: the CLI does not use it", path)
		case !trusted(info):
			err = fmt.Errorf("%s belongs to another user: the CLI does not use it", path)
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
