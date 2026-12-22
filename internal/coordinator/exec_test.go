package coordinator

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestExecuteProcess is the hive or the harness of another test, as
// HIVE_TEST_EXECUTE names. Hive executes the harness. The harness reads one
// line, prints it, and exits with status 7.
func TestExecuteProcess(t *testing.T) {
	switch os.Getenv("HIVE_TEST_EXECUTE") {
	case "":
		t.Skip("runs only as a process of another test")
	case "hive":
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		args := []string{"-test.run=^TestExecuteProcess$", "an argument"}
		if err := os.Setenv("HIVE_TEST_EXECUTE", "harness"); err != nil {
			t.Fatal(err)
		}
		err = execute(self, "harness", args, os.Environ())
		var exit *ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.Status)
		}
		t.Fatalf("execute() = %v", err)
	case "harness":
		waitForInterrupt()
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		fmt.Printf("%s read %q\n", os.Args[len(os.Args)-1], line)
		os.Exit(7)
	}
}

func hiveProcess() *exec.Cmd {
	hive := exec.Command(os.Args[0], "-test.run=^TestExecuteProcess$")
	hive.Env = append(os.Environ(), "HIVE_TEST_EXECUTE=hive")
	hive.Stderr = os.Stderr
	return hive
}

func TestExecuteGivesTheHarnessTheStreamsAndItsStatus(t *testing.T) {
	hive := hiveProcess()
	hive.Stdin = strings.NewReader("typed\n")
	out, err := hive.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("hive ended with %v; want status 7", err)
	}
	if want := `an argument read "typed\n"`; !strings.Contains(string(out), want) {
		t.Fatalf("output = %q; want %q", out, want)
	}
}
