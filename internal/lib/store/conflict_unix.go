//go:build !windows

package store

// openConflict is false: an open file does not stop a rename or a remove.
func openConflict(error) bool { return false }
