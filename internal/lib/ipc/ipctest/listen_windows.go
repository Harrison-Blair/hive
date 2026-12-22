package ipctest

import (
	"net"
	"os"

	"github.com/Microsoft/go-winio"
)

// Listen listens on the named pipe name.
func Listen(name string) (net.Listener, error) { return winio.ListenPipe(name, nil) }

// ListenHerdr listens as herdr does for HERDR_SOCKET_PATH=path: on the pipe
// with that path in its name, with a marker file at the path.
func ListenHerdr(path string) (net.Listener, error) {
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		return nil, err
	}
	return Listen(`\\.\pipe\` + path)
}
