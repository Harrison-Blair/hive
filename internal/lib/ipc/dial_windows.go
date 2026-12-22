package ipc

import (
	"context"
	"net"

	"github.com/Microsoft/go-winio"
)

// PipePrefix starts the name of each local named pipe.
const PipePrefix = `\\.\pipe\`

// Dial connects to the named pipe name, which starts with PipePrefix. It
// waits for a free instance of the pipe until ctx ends.
func Dial(ctx context.Context, name string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, name)
}
