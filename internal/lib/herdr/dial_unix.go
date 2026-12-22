//go:build !windows

package herdr

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strings"

	"github.com/Harrison-Blair/hive/internal/lib/ipc"
)

func dial(ctx context.Context, path string) (net.Conn, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("herdr socket: %s: no such file", path)
		}
		return nil, fmt.Errorf("herdr socket: %s: %s", path, plainError(err))
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeSocket == 0 {
		return nil, fmt.Errorf("herdr socket: %s: not a socket", path)
	}
	conn, err := ipc.Dial(ctx, path)
	if err != nil {
		return nil, callFailure(ctx, fmt.Errorf("herdr socket: %s: %s", path, socketDialMessage(path, err)))
	}
	return conn, nil
}

func socketDialMessage(path string, err error) string {
	message := plainError(err)
	message = strings.TrimPrefix(message, "dial unix "+path+": ")
	return strings.TrimPrefix(message, "connect: ")
}
