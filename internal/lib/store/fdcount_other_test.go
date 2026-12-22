//go:build !linux

package store

import "testing"

// openFDCount is 0: only Linux has /proc. On Windows, storetest.Free fails
// while a handle of the lock file is open.
func openFDCount(*testing.T) int { return 0 }
