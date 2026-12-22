package worktree

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSamePathKnowsTheSpellingsOfWindows(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Repo")
	for _, other := range []string{strings.ToUpper(dir), filepath.ToSlash(dir), `\\?\` + dir, dir + `\`} {
		if !SamePath(dir, other) {
			t.Errorf("SamePath(%q, %q) = false; want true", dir, other)
		}
	}
	if SamePath(dir, dir+"2") {
		t.Error("SamePath() = true for two directories; want false")
	}
	if got := Resolve(`\\?\UNC\host\share\repo`); got != `\\host\share\repo` {
		t.Errorf("Resolve(UNC) = %q; want \\\\host\\share\\repo", got)
	}
}
