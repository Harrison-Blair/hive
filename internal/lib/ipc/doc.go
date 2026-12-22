// Package ipc connects to the local endpoints of herdr and of the harnesses: a
// Unix socket, or a named pipe on Windows. dial_unix.go and dial_windows.go
// own the connection of each system.
package ipc
