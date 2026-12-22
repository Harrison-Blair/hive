package harness

import (
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/Harrison-Blair/hive/internal/lib/herdr"
)

const onWindows = runtime.GOOS == "windows"

// herdr gives the top process of the agent in a Windows pane, under the name
// of its file. That is the harness itself, or a program that started it: node
// for a harness from npm, or cmd for a .cmd file.
const (
	nodeProcess = "node.exe"
	cmdProcess  = "cmd.exe"
)

// nodeScripts holds the scripts that start each harness with node: the npm
// package of Codex and of Pi, and the launcher of the Pi installer.
var nodeScripts = map[string]*regexp.Regexp{
	"codex": regexp.MustCompile(`(?i)[\\/]@openai[\\/]codex[\\/]bin[\\/]codex\.js$`),
	"pi":    regexp.MustCompile(`(?i)[\\/](pi-launcher\.js|pi-coding-agent[\\/]dist[\\/](bundle[\\/])?cli\.js)$`),
}

// windowsProcess reports whether process is a Windows process that runs
// profile. The names end in .exe, so no process of another system matches.
func windowsProcess(profile Profile, process herdr.Process) bool {
	name := strings.ToLower(process.Name)
	switch name {
	case nodeProcess:
		script := nodeScripts[profile.Kind()]
		return script != nil && script.MatchString(firstOperand(process.Argv))
	case cmdProcess:
		// cmd /c COMMAND: the command is one argument or several, and herdr
		// gives a quoted path without its quotes, so the path can hold spaces.
		run := slices.IndexFunc(process.Argv, func(arg string) bool { return strings.EqualFold(arg, "/c") })
		if run < 0 {
			return false
		}
		command := strings.TrimLeft(strings.Join(process.Argv[run+1:], " "), `" `)
		return regexp.MustCompile(`(?i)^([^"]*[\\/])?` + profile.Kind() + `(\.cmd|\.exe)?("|\s|$)`).MatchString(command)
	}
	base, isExe := strings.CutSuffix(name, ".exe")
	return isExe && slices.Contains(profile.ProcessNames(), base)
}

// firstOperand returns the first argument of argv, after the program, that is
// not a flag. For node it is the script.
func firstOperand(argv []string) string {
	for index, arg := range argv {
		if index > 0 && !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

// unclear reports whether process can run a harness but shows no arguments,
// for example because herdr could not read them.
func unclear(process herdr.Process) bool {
	name := strings.ToLower(process.Name)
	return (name == nodeProcess || name == cmdProcess) && len(process.Argv) == 0
}
