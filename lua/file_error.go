package lua

import (
	"errors"
	"os"
	"strings"
	"syscall"
)

func fileErrorMessage(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		msg := errno.Error()
		if msg != "" {
			msg = strings.ToUpper(msg[:1]) + msg[1:]
		}
		return msg
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

func fileErrno(err error) int64 {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return int64(errno)
	}
	return 0
}

func fileErrorResult(err error) []Value {
	return []Value{nil, fileErrorMessage(err), fileErrno(err)}
}

// FileErrorMessage returns the strerror-style message used by luaL_fileresult.
func FileErrorMessage(err error) string { return fileErrorMessage(err) }

// FileErrno extracts the errno value from err, or 0.
func FileErrno(err error) int64 { return fileErrno(err) }

// FileErrorResult mirrors luaL_fileresult: nil, message, errno.
func FileErrorResult(err error) []Value { return fileErrorResult(err) }
