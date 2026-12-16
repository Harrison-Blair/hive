package harness

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"time"

	hivelog "github.com/Harrison-Blair/hive/internal/lib/log"
)

// updateTimeout bounds one update command. A test can shorten it.
var updateTimeout = 60 * time.Second

// Update runs "BINARY update", the update command of each harness CLI, and
// returns its output and the cause of a failure. The command gets no input, so
// it cannot stop at a question or take what the user types. It stays in the
// process group of hive, so Ctrl+C in the terminal ends both. At the limit
// hive ends the command, but a process that the command started can continue.
// Update writes one log event "external process".
func Update(ctx context.Context, binary string, logger *slog.Logger) (string, error) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "update")
	// A child of the command can keep the output pipe open after the kill.
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("did not finish within %g s", updateTimeout.Seconds())
	}
	attrs := []any{"binary", binary, "args", []string{"update"}, "duration_ms", time.Since(started).Milliseconds(), hivelog.Body(string(out))}
	if err != nil {
		logger.Error("external process", append(attrs, "error", err.Error())...)
	} else {
		logger.Debug("external process", attrs...)
	}
	return string(out), err
}
