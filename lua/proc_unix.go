//go:build unix && !ios

package lua

import (
	"os/exec"
	"syscall"
)

// shellCommand builds the command used by os.execute and io.popen.  The C
// implementations both go through the system shell.
func shellCommand(command string) *exec.Cmd {
	return exec.Command("sh", "-c", command)
}

// ShellCommand is the exported form used by the io extension.
func ShellCommand(command string) *exec.Cmd { return shellCommand(command) }

// processResult converts a command result into Lua's
// true/nil, "exit"/"signal", code convention.
func processResult(err error) []Value {
	if err == nil {
		return []Value{true, "exit", int64(0)}
	}
	if ee, ok := err.(*exec.ExitError); ok {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				return []Value{nil, "signal", int64(ws.Signal())}
			}
			return []Value{nil, "exit", int64(ws.ExitStatus())}
		}
		return []Value{nil, "exit", int64(ee.ExitCode())}
	}
	return fileErrorResult(err)
}

// cpuSeconds reports process CPU time, matching C's clock()/CLOCKS_PER_SEC.
func cpuSeconds() float64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	return float64(ru.Utime.Sec+ru.Stime.Sec) +
		float64(ru.Utime.Usec+ru.Stime.Usec)/1e6
}
