//go:build !windows

package harness

// codexCommand returns the program of codex. It needs no script.
func codexCommand() (binary string, script []string, err error) { return "codex", nil, nil }
