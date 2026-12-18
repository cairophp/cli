//go:build !unix

package main

// checkSocket has no owner or mode to check where files have none: the
// socket is under the user's profile there.
func checkSocket(string) error { return nil }
