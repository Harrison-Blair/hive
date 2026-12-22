package harness

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Harrison-Blair/hive/internal/guide"
)

// MaxStartLine is the most bytes of a start command line. Herdr agent.start
// types the line into the pane shell, and a shell in canonical mode can cut a
// line at 4095 bytes. See
// reference/dogfood/friction/entries/resolved/agent-start-line-cut-at-4095-bytes.md.
const MaxStartLine = 4000

// startText returns the guide text as one line. On Windows it has no double
// quote, because the launcher scripts of npm and of the Pi installer can
// damage one.
func startText(text string) string {
	line := guide.OneLine(text)
	if onWindows {
		return strings.ReplaceAll(line, `"`, "'")
	}
	return line
}

// SpawnArgs builds the full argument list for agent.start. It adds the trust
// arguments of the harness. Bare hive calls profile.Args directly, so the
// coordinator can show the trust dialog.
func SpawnArgs(profile Profile, model string, inbox, guideArgs []string) []string {
	var extra []string
	if trust := profile.Trust(); trust.NoMethod == "" {
		extra = trust.Args
	}
	return profile.Args(model, slices.Concat(extra, inbox, guideArgs))
}

// StartLineLength returns the bytes of the start command line of binary and
// args, with each argument in single quotes, as herdr types it. Each single
// quote in an argument counts as four bytes: it ends the quote, adds an
// escaped quote, and starts a new quote.
func StartLineLength(binary string, args []string) int {
	length := len(binary)
	for _, arg := range args {
		length += len(" ''") + len(arg) + 3*strings.Count(arg, "'")
	}
	return length
}

// CheckStartLine fails when the start command line of binary and args is
// longer than MaxStartLine.
func CheckStartLine(binary string, args []string) error {
	if length := StartLineLength(binary, args); length > MaxStartLine {
		return fmt.Errorf("the start command is %d bytes, more than the limit of %d bytes: use a shorter --model", length, MaxStartLine)
	}
	return nil
}
