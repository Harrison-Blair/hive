package graph

import (
	"context"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

// gitCounter is a slog handler that counts the git events.
type gitCounter struct {
	mu *sync.Mutex
	n  *int
}

func (h gitCounter) Enabled(context.Context, slog.Level) bool { return true }
func (h gitCounter) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "git" {
		h.mu.Lock()
		*h.n++
		h.mu.Unlock()
	}
	return nil
}
func (h gitCounter) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h gitCounter) WithGroup(string) slog.Handler      { return h }

// TestCheckoutReadStartsNoMoreGitProcesses counts the git processes of one
// checkout read: 2 on a branch, 3 on a detached head, and 1 outside Git, as
// before the read of the top directory.
func TestCheckoutReadStartsNoMoreGitProcesses(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
	}
	git("init", "-b", "main")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial")
	count := func(path string) (int, string) {
		n := 0
		logger := slog.New(gitCounter{mu: &sync.Mutex{}, n: &n})
		label, _ := checkout(context.Background(), path, logger)
		return n, label
	}
	if n, label := count(dir); n != 2 || label != "main" {
		t.Errorf("branch: %d git processes, label %q; want 2, main", n, label)
	}
	git("checkout", "--detach")
	if n, label := count(dir); n != 3 || !strings.HasPrefix(label, "detached · ") {
		t.Errorf("detached head: %d git processes, label %q; want 3, detached", n, label)
	}
	if n, label := count(t.TempDir()); n != 1 || label != "no checkout" {
		t.Errorf("outside Git: %d git processes, label %q; want 1, no checkout", n, label)
	}
}
