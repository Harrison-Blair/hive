package harness

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
)

// claudeInbox returns the inbox pipe of the Claude Code process pid, and the
// auth line that the pipe needs before a message.
func claudeInbox(pid int) (path string, auth []byte, err error) {
	config := os.Getenv("CLAUDE_CONFIG_DIR")
	if config == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", nil, err
		}
		config = filepath.Join(home, ".claude")
	}
	return claudeSession(filepath.Join(config, "sessions"), pid)
}

// piInbox returns the pipe of the hive-inbox extension in pane. herdr can
// report the launcher of pi, so its PID does not lead to the pipe.
func piInbox(_ context.Context, paneID string, _ *slog.Logger) (string, error) {
	return piPipe(os.Getenv("HERDR_SOCKET_PATH"), paneID), nil
}
