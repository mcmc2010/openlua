//go:build !unix && !windows && !js && !ios

package lua

import "time"

func processResult(err error) []Value {
	if err == nil {
		return []Value{true, "exit", int64(0)}
	}
	return []Value{nil, err.Error()}
}

var processStart = time.Now()

// cpuSeconds falls back to wall time on platforms without getrusage.
func cpuSeconds() float64 {
	return time.Since(processStart).Seconds()
}
