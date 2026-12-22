//go:build !windows

package coordinator

import "syscall"

// execute replaces this process with the program at path. It returns only on
// an error.
func execute(path, binary string, args, env []string) error {
	return syscall.Exec(path, append([]string{binary}, args...), env)
}
