//go:build !unix

package main

import (
	"fmt"
	"os"
)

// trusted has no owner to check where files have no Unix owner.
func trusted(os.FileInfo) bool { return true }

// trustedDir has no owner to check either.
func trustedDir(os.FileInfo) bool { return true }

// sharedDir has no owner to check either.
func sharedDir(os.FileInfo) bool { return false }

// openOwn opens the file at path when it is a file.
func openOwn(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		f.Close()
		if err == nil {
			err = fmt.Errorf("%s is not a file: the CLI does not use it", path)
		}
		return nil, err
	}
	return f, nil
}
