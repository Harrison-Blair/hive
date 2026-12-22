// Package agenttest gives the agent command tests a fake herdr server, a fake
// harness message socket, and log helpers.
//
// herdr.go owns the fake herdr server, a test Git repository, and a test
// home. socket.go owns the fake inboxes of Claude
// Code and of the Pi extension, and socket_unix.go and socket_windows.go their
// addresses. logs.go reads the command log events of a test home and captures the
// events of one logger.
package agenttest
