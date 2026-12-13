package graph

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"
)

// checkout reads the Git state of the directory where the agent started. It
// returns the label of the card and the top directory of the checkout, which
// is empty outside a checkout and when the state cannot be read.
func checkout(ctx context.Context, dir string, logger *slog.Logger) (string, string) {
	git := func(args ...string) (string, string, error) {
		start := time.Now()
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if logger != nil {
			attrs := []any{"component", "git", "cwd", dir, "args", args, "duration_ms", time.Since(start).Milliseconds()}
			level := gitLevel(ctx, args, stderr.String(), err)
			switch {
			case level == slog.LevelError && err != nil:
				attrs = append(attrs, "error", err.Error())
			case level == slog.LevelError:
				attrs = append(attrs, "error", "git reported an error")
			case err != nil:
				attrs = append(attrs, "exit_code", cmd.ProcessState.ExitCode())
			}
			logger.Log(ctx, level, "git", attrs...)
		}
		return strings.TrimSpace(string(out)), stderr.String(), err
	}
	if dir == "" {
		return "checkout unavailable", ""
	}
	out, stderr, err := git("rev-parse", "--is-inside-work-tree", "--show-toplevel")
	inside, top, _ := strings.Cut(out, "\n")
	if inside == "false" {
		return "no checkout", ""
	}
	if err != nil {
		if ctx.Err() == nil && strings.Contains(stderr, "not a git repository") {
			return "no checkout", ""
		}
		return "checkout unavailable", ""
	}
	if inside != "true" {
		return "no checkout", ""
	}
	branch, _, err := git("symbolic-ref", "--quiet", "--short", "HEAD")
	if err == nil && branch != "" {
		return branch, top
	}
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 || ctx.Err() != nil {
		return "checkout unavailable", ""
	}
	commit, _, err := git("rev-parse", "--short", "HEAD")
	if err != nil || commit == "" {
		return "checkout unavailable", ""
	}
	return "detached · " + commit, top
}

// Trace output can surround or repeat a diagnostic. Only Git's C-locale
// diagnostic lines and the command result determine the level.
func gitLevel(ctx context.Context, args []string, stderr string, err error) slog.Level {
	code := 0
	if err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok || ctx.Err() != nil {
			return slog.LevelError
		}
		code = exit.ExitCode()
	}
	// A quiet symbolic-ref exits 1 on a detached HEAD.
	expected := code == 0 || code == 1 && args[0] == "symbolic-ref"
	level := slog.LevelDebug
	for line := range strings.Lines(stderr) {
		switch {
		case strings.HasPrefix(line, "warning: "):
			level = slog.LevelWarn
		case strings.HasPrefix(line, "error: "):
			return slog.LevelError
		case strings.HasPrefix(line, "fatal: "):
			// Outside a worktree, --show-toplevel exits 128. A broken
			// gitdir link has a different fatal diagnostic.
			outside := strings.HasPrefix(line, "fatal: not a git repository (or any ") ||
				strings.TrimSpace(line) == "fatal: this operation must be run in a work tree"
			if !outside || code != 128 || args[1] != "--is-inside-work-tree" {
				return slog.LevelError
			}
			expected = true
		}
	}
	if !expected {
		return slog.LevelError
	}
	return level
}
