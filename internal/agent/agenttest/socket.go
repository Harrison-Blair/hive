package agenttest

import (
	"bufio"
	"testing"

	"github.com/Harrison-Blair/hive/internal/lib/ipc/ipctest"
)

// ListenClaude listens on the inbox of the Claude Code process in pane, in
// the directories that NewHerdr sets. It returns the channel of the message
// lines that arrive, one line for each connection.
func ListenClaude(t testing.TB, pane Pane) <-chan string {
	t.Helper()
	address, auth := claudeInbox(t, pane)
	return listen(t, address, auth)
}

// ListenPi listens on the inbox of the hive-inbox extension of Pi in pane, in
// the directories that NewHerdr sets. It returns the channel of the lines
// that arrive, one line for each connection.
func ListenPi(t testing.TB, pane Pane) <-chan string {
	t.Helper()
	return listen(t, piInbox(t, pane), "")
}

// listen gives the message line of each connection to address. When auth is
// not empty, it must be the line before the message.
func listen(t testing.TB, address, auth string) <-chan string {
	t.Helper()
	listener, err := ipctest.Listen(address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	lines := make(chan string, 8)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			reader := bufio.NewReader(conn)
			line, _ := reader.ReadString('\n')
			if auth != "" {
				if line == auth {
					line, _ = reader.ReadString('\n')
				} else {
					line = "no auth line before " + line
				}
			}
			_ = conn.Close()
			lines <- line
		}
	}()
	return lines
}
