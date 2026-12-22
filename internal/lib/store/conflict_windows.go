package store

import (
	"errors"

	"golang.org/x/sys/windows"
)

// openConflict reports whether err can come from another open handle of the
// file. Windows gives ERROR_ACCESS_DENIED when a rename replaces an open file
// and when an open meets a file that is about to go.
func openConflict(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}
