package graph

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/Harrison-Blair/hive/internal/agent/list"
	"github.com/charmbracelet/x/ansi"
)

func TestCheckoutReportsCurrentGitState(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "first")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial")
	ctx := context.Background()
	if got, _ := checkout(ctx, dir, nil); got != "first" {
		t.Fatalf("branch = %q; want first", got)
	}
	e := entry("worker", "", "idle", "pi", "model", 0)
	e.Cwd = dir
	m := New(Options{Fetch: fetchOf([]list.Entry{e}), Now: func() time.Time { return clock }, Checkout: func(ctx context.Context, path string) (string, string) {
		return checkout(ctx, path, nil)
	}})
	m = update(t, m, m.fetch()())
	if !strings.Contains(screen(m), "first") {
		t.Fatalf("first refresh does not show branch:\n%s", screen(m))
	}
	git("checkout", "-b", "second")
	if got, _ := checkout(ctx, dir, nil); got != "second" {
		t.Fatalf("changed branch = %q; want second", got)
	}
	m = update(t, m, m.fetch()())
	if !strings.Contains(screen(m), "second") || strings.Contains(screen(m), "first") {
		t.Fatalf("second refresh does not show changed branch:\n%s", screen(m))
	}
	short := git("rev-parse", "--short", "HEAD")
	git("checkout", "--detach")
	if got, _ := checkout(ctx, dir, nil); got != "detached · "+short {
		t.Fatalf("detached = %q; want detached · %s", got, short)
	}
	if got, _ := checkout(ctx, t.TempDir(), nil); got != "no checkout" {
		t.Fatalf("outside Git = %q; want no checkout", got)
	}
	if got, _ := checkout(ctx, filepath.Join(dir, "missing"), nil); got != "checkout unavailable" {
		t.Fatalf("missing directory = %q; want checkout unavailable", got)
	}
}

// TestCheckoutReadsTheTopDirectory reads two repositories on main and a
// subdirectory of one: the top directory is the same only in one
// repository, and empty outside Git.
func TestCheckoutReadsTheTopDirectory(t *testing.T) {
	ctx := context.Background()
	one, two := repository(t), repository(t)
	if err := os.Mkdir(filepath.Join(one, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	labelOne, topOne := checkout(ctx, one, nil)
	labelSub, topSub := checkout(ctx, filepath.Join(one, "sub"), nil)
	labelTwo, topTwo := checkout(ctx, two, nil)
	if labelOne != "main" || labelSub != "main" || labelTwo != "main" {
		t.Fatalf("labels = %q, %q, %q; want main each", labelOne, labelSub, labelTwo)
	}
	if topOne == "" || topOne != topSub || topOne == topTwo {
		t.Fatalf("tops = %q (one), %q (one/sub), %q (two); want one top for one and its subdirectory, and another for two", topOne, topSub, topTwo)
	}
	if label, top := checkout(ctx, t.TempDir(), nil); label != "no checkout" || top != "" {
		t.Fatalf("outside Git = %q, %q; want no checkout and no top", label, top)
	}
	if label, top := checkout(ctx, filepath.Join(t.TempDir(), "missing"), nil); label != "checkout unavailable" || top != "" {
		t.Fatalf("missing directory = %q, %q; want checkout unavailable and no top", label, top)
	}
}

// repository makes a Git repository on main with one commit.
func repository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
	}
	return dir
}

// TestCheckoutTopsGroupTheModel reads real checkouts through the model: a
// and b start in two directories of one repository and are one box; c
// starts in another repository on main and d outside Git, and neither is in
// a box.
func TestCheckoutTopsGroupTheModel(t *testing.T) {
	one, two := repository(t), repository(t)
	if err := os.Mkdir(filepath.Join(one, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	cwds := map[string]string{"r": t.TempDir(), "a": one, "b": filepath.Join(one, "sub"), "c": two, "d": t.TempDir()}
	var entries []list.Entry
	for _, name := range []string{"r", "a", "b", "c", "d"} {
		parent := "r"
		if name == "r" {
			parent = ""
		}
		e := entry(name, parent, "idle", "pi", "m", 0)
		e.Cwd = cwds[name]
		entries = append(entries, e)
	}
	m := New(Options{Fetch: fetchOf(entries), Now: func() time.Time { return clock }, Checkout: func(ctx context.Context, path string) (string, string) {
		return checkout(ctx, path, nil)
	}})
	m = update(t, m, tea.WindowSizeMsg{Width: 200, Height: 40})
	m = update(t, m, m.fetch()())
	text := screen(m)
	if n := strings.Count(text, "╭─ main "); n != 1 {
		t.Fatalf("%d main boxes; want 1 (a and b):\n%s", n, text)
	}
	b := m.board()
	var left, right int
	for _, line := range b.lines {
		line = ansi.Strip(line)
		if i := strings.Index(line, "╭─ main "); i >= 0 {
			left = utf8.RuneCountInString(line[:i])
			right = left + slices.Index([]rune(line)[left:], '╮')
		}
	}
	for name, in := range map[string]bool{"a": true, "b": true, "c": false, "d": false} {
		s := b.cards[name]
		if inside := s.left > left && s.left+s.width <= right; inside != in {
			t.Errorf("card %s in columns %d to %d, box in columns %d to %d: inside = %v; want %v\n%s", name, s.left, s.left+s.width-1, left, right, inside, in, text)
		}
	}
}
