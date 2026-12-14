package lua

// ProcessHandle is implemented by *exec.Cmd.  io.popen keeps it so close can
// report the process status.
type ProcessHandle interface {
	Wait() error
}

// ProcessResult converts a command result into Lua's
// true/nil, "exit"/"signal", code convention.
func ProcessResult(err error) []Value { return processResult(err) }
