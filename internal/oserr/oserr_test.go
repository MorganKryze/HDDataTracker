package oserr

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestPlainNamesTheCauseAndKeepsIt(t *testing.T) {
	dir := t.TempDir()
	_, missing := os.ReadFile(filepath.Join(dir, "absent.json"))
	_, isDir := os.ReadFile(dir)
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"missing file", missing, "file not found"},
		{"access denied", &fs.PathError{Op: "open", Path: "/x", Err: syscall.EACCES}, "access denied"},
		{"executable format", &fs.PathError{Op: "fork/exec", Path: "/x", Err: syscall.ENOEXEC}, "unknown executable format"},
		{"directory", isDir, "it is a directory"},
		{"path through a file", &fs.PathError{Op: "open", Path: "/x/y", Err: syscall.ENOTDIR}, "a path element is not a directory"},
		{"other errno", &fs.PathError{Op: "write", Path: "/x", Err: syscall.EPIPE}, "system error 32"},
		{"other error", errors.New("boom"), "system error"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.err == nil {
				t.Fatal("no error to rewrite")
			}
			got := Plain(c.err)
			if got.Error() != c.want {
				t.Errorf("reason %q, want %q", got.Error(), c.want)
			}
			// The system's own text, the path and the operation never reach the reason.
			for _, raw := range []string{"no such file", "permission denied", "exec format error", "broken pipe", "boom", "open ", "fork/exec", "/x", dir} {
				if strings.Contains(got.Error(), raw) {
					t.Errorf("reason copies the system text (%q): %q", raw, got.Error())
				}
			}
			if !errors.Is(got, c.err) {
				t.Errorf("the cause %v is lost", c.err)
			}
		})
	}
	if Plain(nil) != nil {
		t.Error("nil rewritten into an error")
	}
}
