package store

import (
	"errors"
	"time"
)

// ErrLockTimeout reports that the bounded lock wait ended.
var ErrLockTimeout = errors.New("store lock timeout")

const defaultLockWait = 2 * time.Second

// withLock runs fn with the store lock. It waits at most wait for the lock.
func (s *Store) withLock(wait time.Duration, fn func() error) error {
	if err := s.checkLock(); err != nil {
		return err
	}
	file, err := acquireLock(s.lockPath(), wait)
	if err != nil {
		return err
	}
	defer unlock(file)
	return fn()
}
