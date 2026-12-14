//go:build ios

package lua

import "time"

// iOS has no process execution; io.popen/os.execute are stubbed elsewhere.
// processResult is still needed by the shared file-close path.
func processResult(err error) []Value {
	if err == nil {
		return []Value{true, "exit", int64(0)}
	}
	return []Value{nil, err.Error()}
}

var processStart = time.Now()

// cpuSeconds falls back to wall time; getrusage is not available on iOS.
func cpuSeconds() float64 {
	return time.Since(processStart).Seconds()
}
