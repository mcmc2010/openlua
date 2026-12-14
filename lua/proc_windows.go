//go:build windows

package lua

import (
	"os/exec"
	"time"
)

func shellCommand(command string) *exec.Cmd {
	return exec.Command("cmd", "/C", command)
}

// ShellCommand is the exported form used by the io extension.
func ShellCommand(command string) *exec.Cmd { return shellCommand(command) }

func processResult(err error) []Value {
	if err == nil {
		return []Value{true, "exit", int64(0)}
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return []Value{nil, "exit", int64(ee.ExitCode())}
	}
	return fileErrorResult(err)
}

var processStart = time.Now()

// cpuSeconds falls back to wall time on Windows.
func cpuSeconds() float64 {
	return time.Since(processStart).Seconds()
}
