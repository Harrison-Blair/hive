package harness

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unsafe"

	"github.com/Harrison-Blair/hive/internal/lib/herdr"
	"golang.org/x/sys/windows"
)

// checkClear returns an error when info, which has no process of profile, does
// not prove that the harness ended. A process can show no arguments, for
// example because herdr could not read them. And herdr gives only the shell
// when the shell runs two agents, so a descendant of the shell can be the
// harness.
func checkClear(profile Profile, info herdr.ProcessInfo) error {
	unclear := errors.New("the process data does not show what the pane runs")
	if len(info.ForegroundProcesses) == 0 {
		return unclear
	}
	for _, process := range info.ForegroundProcesses {
		if len(process.Argv) == 0 && canRun(profile, process.Name) {
			return unclear
		}
		if process.PID != info.ShellPID {
			continue
		}
		names, err := descendantNames(info.ShellPID)
		if err != nil {
			return fmt.Errorf("list the processes: %w", err)
		}
		if slices.ContainsFunc(names, func(name string) bool { return canRun(profile, name) }) {
			return unclear
		}
	}
	return nil
}

// canRun reports whether the program name can be the harness of profile, or
// a program that can run it.
func canRun(profile Profile, name string) bool {
	return strings.EqualFold(name, cmdProcess) ||
		strings.EqualFold(name, nodeProcess) && nodeScripts[profile.Kind()] != nil ||
		windowsProcess(profile, herdr.Process{Name: name})
}

// descendantNames returns the name of each process that the process pid or one
// of its descendants started.
func descendantNames(pid int) ([]string, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()
	children := map[uint32][]windows.ProcessEntry32{}
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		children[entry.ParentProcessID] = append(children[entry.ParentProcessID], entry)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	var names []string
	// Windows uses a process ID again, so a parent ID can make a loop.
	seen := map[uint32]bool{uint32(pid): true}
	for pending := []uint32{uint32(pid)}; len(pending) > 0; pending = pending[1:] {
		for _, child := range children[pending[0]] {
			if !seen[child.ProcessID] {
				seen[child.ProcessID] = true
				names = append(names, windows.UTF16ToString(child.ExeFile[:]))
				pending = append(pending, child.ProcessID)
			}
		}
	}
	return names, nil
}
