package harness

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// codexCommand returns the program of codex, and the script that comes before
// its arguments. npm installs codex.cmd, and cmd would read the quotes and the
// line breaks of a message as its own syntax. So hive runs the script of the
// package with node, as codex.cmd does.
func codexCommand() (binary string, script []string, err error) {
	path, err := exec.LookPath("codex")
	if err != nil {
		return "", nil, err
	}
	if strings.EqualFold(filepath.Ext(path), ".exe") {
		return path, nil, nil
	}
	dir := filepath.Dir(path)
	main := filepath.Join(dir, "node_modules", "@openai", "codex", "bin", "codex.js")
	if _, err := os.Stat(main); err != nil {
		return "", nil, fmt.Errorf("%s is not an npm install of codex: %w", path, err)
	}
	node := filepath.Join(dir, "node.exe")
	if _, err := os.Stat(node); err != nil {
		if node, err = exec.LookPath("node"); err != nil {
			return "", nil, err
		}
	}
	return node, []string{main}, nil
}
