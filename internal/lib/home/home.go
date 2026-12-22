// Package home resolves the hive home.
package home

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Harrison-Blair/hive/internal/lib/paths"
)

// Resolve returns the hive home: envHome when it is not empty, otherwise
// ~/.hive. A relative envHome is relative to cwd. Resolve does not create the
// home.
func Resolve(envHome, cwd string) (string, error) {
	if envHome != "" {
		path, err := paths.Absolute(cwd, envHome)
		if err != nil {
			return "", fmt.Errorf("hive home: %w", err)
		}
		return resolvePath(path), nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("hive home: %w", err)
	}
	return resolvePath(filepath.Join(userHome, ".hive")), nil
}

func resolvePath(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		return resolved
	}
	return filepath.Clean(absolute)
}
