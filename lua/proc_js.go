//go:build js

package lua

import "time"

func processResult(err error) []Value {
	if err == nil {
		return []Value{true, "exit", int64(0)}
	}
	return []Value{nil, err.Error()}
}

var processStart = time.Now()

func cpuSeconds() float64 {
	return time.Since(processStart).Seconds()
}
