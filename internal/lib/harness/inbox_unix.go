//go:build !windows

package harness

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
)

// claudeInbox returns the inbox socket of the Claude Code process pid. Claude
// Code 2.1.314 binds $XDG_RUNTIME_DIR/cc-socks/<pid>.sock, and falls back to
// /tmp/cc-socks-<uid> when it cannot use that directory. It needs no auth
// line there.
func claudeInbox(pid int) (path string, auth []byte, err error) {
	path, err = socketPath("cc-socks", pid, filepath.Join(os.TempDir(), "cc-socks-"+strconv.Itoa(os.Getuid())))
	return path, nil, err
}

// piInbox returns the socket of the hive-inbox extension of the Pi process in
// pane.
func piInbox(ctx context.Context, paneID string, logger *slog.Logger) (string, error) {
	process, err := harnessProcess(ctx, piProfile{}, paneID, logger)
	if err != nil {
		return "", err
	}
	return socketPath("hive-pi", process.PID, filepath.Join(os.TempDir(), "hive-pi"))
}

// socketPath returns the socket <pid>.sock of the process pid in
// $XDG_RUNTIME_DIR/sub, or else in the directory fallback.
func socketPath(sub string, pid int, fallback string) (string, error) {
	name := strconv.Itoa(pid) + ".sock"
	var paths []string
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		paths = append(paths, filepath.Join(dir, sub, name))
	}
	paths = append(paths, filepath.Join(fallback, name))
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Mode().Type() == fs.ModeSocket {
			return path, nil
		}
	}
	return "", fmt.Errorf("no message socket at %s", paths[0])
}
