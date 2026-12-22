package harness

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Harrison-Blair/hive/internal/lib/herdr"
	"github.com/Harrison-Blair/hive/internal/lib/ipc"
)

// writeTimeout bounds the write of one message line to a socket.
const writeTimeout = 5 * time.Second

// claudeInbound is the --settings value that makes Claude Code deliver each
// cross-session message without an approval dialog. A session that bypasses
// permission prompts holds a message from an unknown sender by default.
const claudeInbound = `{"crossSessionInbound":"accept"}`

// errUnclearProcess marks a process of which the arguments are missing, so
// hive cannot tell what it runs.
var errUnclearProcess = errors.New("the process data does not show what the pane runs")

// Running reports whether pane has a process of profile among its foreground
// processes. It does not use the agent status of herdr, which can be unknown
// for a live harness. It fails when the process data is unclear.
func Running(ctx context.Context, profile Profile, paneID string, logger *slog.Logger) (bool, error) {
	info, err := herdr.PaneProcessInfo(ctx, paneID, herdr.WithLogger(logger))
	if err != nil {
		return false, err
	}
	if len(processesOf(profile, info)) > 0 {
		return true, nil
	}
	if slices.ContainsFunc(info.ForegroundProcesses, unclear) || onWindows && len(info.ForegroundProcesses) == 0 {
		return false, errUnclearProcess
	}
	return false, nil
}

// harnessProcess returns the process of profile in the foreground group of
// pane. It prefers the group leader, because the harness can start child
// processes with the same name.
func harnessProcess(ctx context.Context, profile Profile, paneID string, logger *slog.Logger) (herdr.Process, error) {
	info, err := herdr.PaneProcessInfo(ctx, paneID, herdr.WithLogger(logger))
	if err != nil {
		return herdr.Process{}, fmt.Errorf("process info of pane %s: %w", paneID, err)
	}
	found := processesOf(profile, info)
	if len(found) == 0 {
		return herdr.Process{}, fmt.Errorf("no %s process in pane %s", profile.Kind(), paneID)
	}
	for _, process := range found {
		if process.PID == info.ForegroundProcessGroupID {
			return process, nil
		}
	}
	return found[0], nil
}

// processesOf returns each foreground process of info that runs profile: its
// name is a process name of profile, or it is a Windows process that does.
func processesOf(profile Profile, info herdr.ProcessInfo) []herdr.Process {
	var found []herdr.Process
	for _, process := range info.ForegroundProcesses {
		if slices.Contains(profile.ProcessNames(), process.Name) || windowsProcess(profile, process) {
			found = append(found, process)
		}
	}
	return found
}

// hasArgPair reports whether argv holds name followed by value.
func hasArgPair(argv []string, name, value string) bool {
	for index := 0; index+1 < len(argv); index++ {
		if argv[index] == name && argv[index+1] == value {
			return true
		}
	}
	return false
}

// writeLine connects to the socket or the pipe at path, writes line and a
// newline, and closes the connection.
func writeLine(ctx context.Context, path string, line []byte) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	conn, err := ipc.Dial(ctx, path)
	if err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	if err := conn.SetWriteDeadline(deadline); err != nil {
		return errors.Join(err, conn.Close())
	}
	_, err = conn.Write(append(line, '\n'))
	return errors.Join(err, conn.Close())
}
