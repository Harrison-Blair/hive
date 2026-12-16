package coordinator

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strings"
	"sync"

	"github.com/Harrison-Blair/hive/internal/lib/harness"
	"github.com/Harrison-Blair/hive/internal/lib/style"
)

// causeLines is the most output lines below the line of a failed update.
const causeLines = 3

// NewUpdate returns the Update function of Options. It updates each harness
// CLI on PATH, all at the same time, and waits for all of them. It writes one
// line for each CLI to out, with the last lines of the output below a failed
// one. It does not name a CLI that is not on PATH.
func NewUpdate(out io.Writer, logger *slog.Logger) func() {
	return func() {
		var names []string
		for _, name := range Harnesses {
			if _, err := exec.LookPath(name); err == nil {
				names = append(names, name)
			}
		}
		if len(names) == 0 {
			return
		}
		_, _ = fmt.Fprintf(out, "updating %s…\n", strings.Join(names, ", "))
		results := make([]string, len(names))
		var running sync.WaitGroup
		for i, name := range names {
			running.Go(func() {
				output, err := harness.Update(context.Background(), name, logger)
				results[i] = updateResult(name, output, err)
			})
		}
		running.Wait()
		_, _ = io.WriteString(out, strings.Join(results, ""))
	}
}

// updateResult gives the lines of one finished update. The mark and the words
// carry the state, so colour only adds.
func updateResult(name, output string, err error) string {
	if err == nil {
		return style.Color(style.Working, "✓") + " " + name + "\n"
	}
	result := fmt.Sprintf("%s %s: update failed (%s)\n", style.Color(style.Error, "✗"), name, err)
	var lines []string
	for line := range strings.Lines(output) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	for _, line := range lines[max(0, len(lines)-causeLines):] {
		result += "    " + line + "\n"
	}
	return result
}
