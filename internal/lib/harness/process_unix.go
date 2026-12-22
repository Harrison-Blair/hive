//go:build !windows

package harness

import "github.com/Harrison-Blair/hive/internal/lib/herdr"

// checkClear returns nil: herdr gives each foreground process of the pane.
func checkClear(Profile, herdr.ProcessInfo) error { return nil }
