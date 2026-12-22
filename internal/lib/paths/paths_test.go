package paths

import (
	"path/filepath"
	"testing"
)

func TestAbsolute(t *testing.T) {
	cwd := t.TempDir()
	other := t.TempDir()
	for _, test := range []struct{ path, want string }{
		{other, other},
		{other + string(filepath.Separator) + ".", other},
		{"sub", filepath.Join(cwd, "sub")},
		{filepath.Join("..", "sub"), filepath.Join(filepath.Dir(cwd), "sub")},
		{"", cwd},
	} {
		if got, err := Absolute(cwd, test.path); err != nil || got != test.want {
			t.Errorf("Absolute(%q) = %q, %v; want %q", test.path, got, err, test.want)
		}
	}
}
