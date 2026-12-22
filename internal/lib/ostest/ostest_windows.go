package ostest

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Script writes the shell script text to dir as the program name: a .cmd file
// that runs the script with the shell of Git.
func Script(dir, name, text string) error {
	// The programs of Git are in GIT\mingw64\libexec\git-core.
	core, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		return err
	}
	shell := filepath.Join(strings.TrimSpace(string(core)), "..", "..", "..", "bin", "sh.exe")
	if _, err := os.Stat(shell); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
		return err
	}
	launcher := "@\"" + shell + "\" \"%~dp0" + name + "\" %*\r\n@exit /b %errorlevel%\r\n"
	return os.WriteFile(filepath.Join(dir, name+".cmd"), []byte(launcher), 0o755)
}

// Forward puts the program name in dir, which runs the program at path.
func Forward(dir, name, path string) error {
	return os.WriteFile(filepath.Join(dir, name+".cmd"), []byte("@\""+path+"\" %*\r\n"), 0o755)
}

// Self puts a copy of the running test binary in dir as the program name.
func Self(dir, name string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	from, err := os.Open(self)
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }()
	to, err := os.Create(filepath.Join(dir, name+".exe"))
	if err != nil {
		return err
	}
	if _, err := io.Copy(to, from); err != nil {
		_ = to.Close()
		return err
	}
	return to.Close()
}

// DenyRead makes the file at path unreadable until the test ends.
func DenyRead(t testing.TB, path string) {
	t.Helper()
	deny(t, path, "(R)")
}

// DenyWrite makes the directory at path refuse a new file until the test
// ends.
func DenyWrite(t testing.TB, path string) {
	t.Helper()
	deny(t, path, "(WD)")
}

// everyone is the well-known SID of each user.
const everyone = "*S-1-1-0"

func deny(t testing.TB, path, right string) {
	t.Helper()
	// A test can replace PATH.
	icacls := filepath.Join(os.Getenv("SystemRoot"), "System32", "icacls.exe")
	if out, err := exec.Command(icacls, path, "/deny", everyone+":"+right).CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command(icacls, path, "/remove:d", everyone).Run() })
}
