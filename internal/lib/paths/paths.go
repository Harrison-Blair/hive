// Package paths resolves the paths that a user gives.
package paths

import (
	"os"
	"path/filepath"
)

// Absolute returns path as an absolute path. A relative path starts at cwd.
// On Windows, \src starts at the root of the volume of cwd, and D:src at the
// current directory of the drive D.
func Absolute(cwd, path string) (string, error) {
	switch {
	case filepath.IsAbs(path):
		return filepath.Clean(path), nil
	case path != "" && os.IsPathSeparator(path[0]):
		return filepath.Join(filepath.VolumeName(cwd)+string(filepath.Separator), path), nil
	case filepath.VolumeName(path) != "":
		return filepath.Abs(path)
	}
	return filepath.Join(cwd, path), nil
}
