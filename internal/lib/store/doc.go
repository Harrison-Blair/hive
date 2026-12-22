// Package store reads and writes bounded JSON records under the hive home.
// store.go owns record access; lock.go owns the bounded lock of WriteIn, with the lock call of each system in lock_unix.go and lock_windows.go; file.go owns the file calls that Windows can refuse while a reader has the file open, and conflict_*.go finds that error; hold.go owns the named locks of Hold; atomic.go owns atomic file replacement; schema.go owns the home schema check.
package store
