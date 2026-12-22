package herdr

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"

	"github.com/Harrison-Blair/hive/internal/lib/ipc"
)

// dial connects to the named pipe of herdr. Its name is the prefix of each
// pipe and then the full path of HERDR_SOCKET_PATH. At the path itself, herdr
// keeps a regular marker file.
func dial(ctx context.Context, path string) (net.Conn, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("herdr socket: %s: no such file", path)
		}
		return nil, fmt.Errorf("herdr socket: %s: %s", path, plainError(err))
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("herdr socket: %s: not a herdr marker file", path)
	}
	conn, err := ipc.Dial(ctx, ipc.PipePrefix+path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("herdr socket: %s: herdr does not listen", path)
	}
	if err != nil {
		return nil, callFailure(ctx, fmt.Errorf("herdr socket: %s: %s", path, plainError(err)))
	}
	return conn, nil
}
