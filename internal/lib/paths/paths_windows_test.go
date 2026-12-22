package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAbsoluteOfAPathWithoutADriveOrADirectory(t *testing.T) {
	current, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ path, want string }{
		{`\src`, `Q:\src`},
		{`/src/app`, `Q:\src\app`},
		{`D:/src`, `D:\src`},
		// The current directory of the drive, not the directory below cwd.
		{filepath.VolumeName(current) + "sub", filepath.Join(current, "sub")},
	} {
		if got, err := Absolute(`Q:\work\dir`, test.path); err != nil || got != test.want {
			t.Errorf("Absolute(%q) = %q, %v; want %q", test.path, got, err, test.want)
		}
	}
}
