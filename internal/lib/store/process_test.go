package store

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Harrison-Blair/hive/internal/lib/store/storetest"
)

// TestHoldLockProcess is the other process of
// TestWithLockTimesOutWhileAnotherProcessHolds. It holds the lock until its
// input ends.
func TestHoldLockProcess(t *testing.T) {
	path := os.Getenv("HIVE_TEST_LOCK")
	if path == "" {
		t.Skip("runs only as the lock holder of another test")
	}
	defer storetest.Lock(t, path)()
	_, _ = os.Stdout.WriteString("held\n")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestWithLockTimesOutWhileAnotherProcessHolds(t *testing.T) {
	store := openStore(t, t.TempDir())
	holder := exec.Command(os.Args[0], "-test.run=^TestHoldLockProcess$")
	holder.Env = append(os.Environ(), "HIVE_TEST_LOCK="+filepath.Join(store.home, "lock"))
	stdin, err := holder.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close(); _ = holder.Wait() })
	if line, err := bufio.NewReader(stdout).ReadString('\n'); line != "held\n" {
		t.Fatalf("holder printed %q, %v; want held", line, err)
	}

	started := time.Now()
	err = store.withLock(300*time.Millisecond, func() error {
		t.Error("the callback ran while another process had the lock")
		return nil
	})
	if took := time.Since(started); !errors.Is(err, ErrLockTimeout) || took < 250*time.Millisecond || took > 2*time.Second {
		t.Fatalf("withLock() = %v after %s; want ErrLockTimeout after about 300 ms", err, took)
	}
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.withLock(10*time.Second, func() error { return nil }); err != nil {
		t.Fatalf("withLock() after the release = %v; want no error", err)
	}
}

// A reader that has the record open does not make a save or a delete fail.
func TestWriteAndRemoveWaitForAReader(t *testing.T) {
	store := openStore(t, t.TempDir())
	collection := []string{"tasks", "one"}
	if err := store.WriteIn(collection, "record", map[string]int{"value": 1}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.home, "tasks", "one", "record.json")
	read := func() {
		t.Helper()
		reader, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(300*time.Millisecond, func() { _ = reader.Close() })
	}
	read()
	if err := store.WriteIn(collection, "record", map[string]int{"value": 2}); err != nil {
		t.Fatalf("WriteIn() with an open reader = %v; want no error", err)
	}
	var record map[string]int
	if err := store.ReadIn(collection, "record", &record); err != nil || record["value"] != 2 {
		t.Fatalf("ReadIn() = %v, %v; want value 2", record, err)
	}
	read()
	if err := store.RemoveIn(collection, "record"); err != nil {
		t.Fatalf("RemoveIn() with an open reader = %v; want no error", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("record directory stat = %v; want it removed", err)
	}
}
