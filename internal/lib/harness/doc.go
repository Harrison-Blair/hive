// Package harness defines the native profile of one harness kind.
//
// harness.go owns the Profile interface, the bounds check, and the lookup.
// registry.go owns the profile registry. claude.go owns the Claude Code profile.
// codex.go owns the Codex profile. pi.go owns the Pi profile, and hive-inbox.ts
// its message extension. message.go owns
// the shared parts of message delivery: the harness process of a pane and the
// socket write. process.go recognizes a harness process of Windows,
// and process_unix.go and process_windows.go check that the process data is
// clear.
// inbox_unix.go and inbox_windows.go find the inbox of a claude or pi process,
// and claude_session.go reads the session files of claude for the Windows one.
// codex_unix.go and codex_windows.go find the program of codex queue. models.go owns the shared parts of model discovery: the start
// of the CLI, the 10 s limit for the list, the JSON stream, the stop after a
// wait of at most 1 s for the exit, and the log event.
// update.go owns the update command of each CLI, its 60 s limit, and its log
// event. startline.go owns the start arguments of a spawn and the length limit
// of the start command line.
package harness
