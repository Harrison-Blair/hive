//go:build !windows

package ipctest

import "net"

// Listen listens on the Unix socket at path.
func Listen(path string) (net.Listener, error) { return net.Listen("unix", path) }

// ListenHerdr listens as herdr does for HERDR_SOCKET_PATH=path.
func ListenHerdr(path string) (net.Listener, error) { return Listen(path) }
