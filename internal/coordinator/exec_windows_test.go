package coordinator

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// waitForInterrupt makes the harness wait for one interrupt when the test
// sends one.
func waitForInterrupt() {
	if os.Getenv("HIVE_TEST_INTERRUPT") == "" {
		return
	}
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	fmt.Println("ready")
	<-interrupts
	fmt.Println("interrupted")
}

// An interrupt goes to hive and to the harness. Hive stays, so the harness
// keeps its terminal and hive still gives its status.
func TestExecuteSurvivesAnInterrupt(t *testing.T) {
	hive := hiveProcess()
	hive.Env = append(hive.Env, "HIVE_TEST_INTERRUPT=1")
	// Windows sends Ctrl+Break, not Ctrl+C, to one process group.
	hive.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	stdin, err := hive.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := hive.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := hive.Start(); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(stdout)
	if line, err := reader.ReadString('\n'); strings.TrimSpace(line) != "ready" {
		t.Fatalf("harness printed %q, %v; want ready", line, err)
	}
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(hive.Process.Pid)); err != nil {
		t.Fatal(err)
	}
	if line, err := reader.ReadString('\n'); strings.TrimSpace(line) != "interrupted" {
		t.Fatalf("harness printed %q, %v; want interrupted", line, err)
	}
	if _, err := io.WriteString(stdin, "typed\n"); err != nil {
		t.Fatal(err)
	}
	rest, err := io.ReadAll(reader)
	if err != nil || !strings.Contains(string(rest), `read "typed\n"`) {
		t.Fatalf("harness printed %q, %v; want the typed line", rest, err)
	}
	var exit *exec.ExitError
	if err := hive.Wait(); !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("hive ended with %v; want status 7", err)
	}
}
