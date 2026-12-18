//go:build unix

package main

import (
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
