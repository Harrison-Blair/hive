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
// when the shell started two agents, so a child of the shell can be the
// harness.
func checkClear(profile Profile, info herdr.ProcessInfo) error {
	unclear := errors.New("the process data does not show what the pane runs")
	if len(info.ForegroundProcesses) == 0 {
		return unclear
	}
	for _, process := range info.ForegroundProcesses {
		if len(process.Argv) == 0 && startsScripts(process.Name) {
			return unclear
		}
	}
	children, err := childNames(info.ShellPID)
	if err != nil {
		return fmt.Errorf("list the processes: %w", err)
	}
	if slices.ContainsFunc(children, func(name string) bool {
		return startsScripts(name) || windowsProcess(profile, herdr.Process{Name: name})
	}) {
		return unclear
	}
	return nil
}

// startsScripts reports whether the program name can run a harness that its
// arguments name.
func startsScripts(name string) bool {
	return strings.EqualFold(name, nodeProcess) || strings.EqualFold(name, cmdProcess)
}

// childNames returns the name of each process that the process pid started.
func childNames(pid int) ([]string, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()
	var names []string
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if int(entry.ParentProcessID) == pid {
			names = append(names, windows.UTF16ToString(entry.ExeFile[:]))
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return names, nil
}
