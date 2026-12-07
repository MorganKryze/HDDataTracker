// Package oserr says in plain words why a system call failed. The text of os and syscall repeats
// internal paths and operations: it never reaches the user.
package oserr

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"
)

type plainError struct {
	reason string
	err    error
}

func (e *plainError) Error() string { return e.reason }

// Unwrap keeps the cause: errors.Is(err, fs.ErrNotExist) stays true after the rewrite.
func (e *plainError) Unwrap() error { return e.err }

// Plain returns err with a plain reason, without the path or the operation, which the caller
// already names. nil stays nil.
func Plain(err error) error {
	if err == nil {
		return nil
	}
	return &plainError{reason: reason(err), err: err}
}

func reason(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "file not found"
	case errors.Is(err, fs.ErrPermission):
		return "access denied"
	case errors.Is(err, syscall.ENOEXEC):
		return "unknown executable format"
	case errors.Is(err, syscall.EISDIR):
		return "it is a directory"
	case errors.Is(err, syscall.ENOTDIR):
		return "a path element is not a directory"
	}
	// The other cases are rare: the number is enough to look them up (man 2 intro).
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return fmt.Sprintf("system error %d", int(errno))
	}
	return "system error"
}
