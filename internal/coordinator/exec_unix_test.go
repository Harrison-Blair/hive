//go:build !windows

package coordinator

// waitForInterrupt does nothing: on Unix the harness replaces hive, so no
// hive is left to survive an interrupt.
func waitForInterrupt() {}
