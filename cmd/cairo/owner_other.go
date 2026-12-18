//go:build !unix

package main

import "os"

// trusted has no owner to check where files have no Unix owner.
func trusted(os.FileInfo) bool { return true }
