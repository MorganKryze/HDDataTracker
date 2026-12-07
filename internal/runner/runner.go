// Package runner starts a connector and returns only what the contract accepts. The connector is
// an untrusted program: it runs without a shell, with a timeout, a minimal environment and a
// bounded output; its whole process group is stopped at the timeout.
package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/MorganKryze/HDDataTracker/contract"
	"github.com/MorganKryze/HDDataTracker/internal/oserr"
)

var (
	ErrTimeout       = errors.New("timed out, connector stopped")
	ErrOutputLimit   = errors.New("output too long, connector stopped")
	ErrProtocol      = errors.New("answer outside the contract")
	ErrBadInput      = errors.New("request refused by the connector")
	ErrNotFound      = errors.New("listing not found")
	ErrRateLimited   = errors.New("shop rate limit reached")
	ErrNotConfigured = errors.New("connector not configured")
)

// ExitError is the exit of a connector with a non zero code.
type ExitError struct {
	Code   int
	Stderr string // at most Limits.MaxStderrBytes bytes
}

func (e *ExitError) Error() string {
	var msg string
	switch e.Code {
	case contract.ExitError:
		msg = "the connector exited with code 1 (error)"
	case contract.ExitBadInput, contract.ExitNotFound, contract.ExitRateLimited, contract.ExitNotConfigured:
		msg = fmt.Sprintf("the connector exited with code %d (%v)", e.Code, e.Unwrap())
	default:
		if e.Code < 0 {
			msg = "the connector was stopped by a signal"
		} else {
			msg = fmt.Sprintf("the connector exited with code %d, unknown to the contract", e.Code)
		}
	}
	if e.Stderr != "" {
		// %q escapes control characters: stderr comes from an untrusted program.
		msg += fmt.Sprintf(": %q", e.Stderr)
	}
	return msg
}

// Unwrap returns the meaning of the code when the contract gives it one.
func (e *ExitError) Unwrap() error {
	switch e.Code {
	case contract.ExitBadInput:
		return ErrBadInput
	case contract.ExitNotFound:
		return ErrNotFound
	case contract.ExitRateLimited:
		return ErrRateLimited
	case contract.ExitNotConfigured:
		return ErrNotConfigured
	}
	return nil
}

// Limits bound one run.
type Limits struct {
	Timeout        time.Duration
	MaxLineBytes   int
	MaxOutputBytes int64
	MaxListings    int // also bounds the number of rejected lines
	MaxStderrBytes int
}

// Bounds per operation. They are not part of the contract: raising them happens here, without
// touching the connectors.
var (
	DescribeLimits = Limits{Timeout: 10 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxListings: 1, MaxStderrBytes: 8 << 10}
	SearchLimits   = Limits{Timeout: 60 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 8 << 20, MaxListings: 1000, MaxStderrBytes: 8 << 10}
	GetLimits      = Limits{Timeout: 20 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxListings: 1, MaxStderrBytes: 8 << 10}
)

// waitDelay is the time left to the connector's outputs to close after it stopped.
const waitDelay = time.Second

// Connector is an installed connector.
type Connector struct {
	Path string
	Env  []string // names of the variables declared in describe, never their values
}

// Rejection is a rejected stdout line, numbered from 1, empty lines included.
type Rejection struct {
	Line   int
	Reason string
}

// SearchResult is the result of a search.
type SearchResult struct {
	Listings  []contract.Listing
	Rejected  []Rejection
	Truncated bool
	Stderr    string
}

// Describe runs `describe` without any declared variable: a connector introduces itself without a key.
func Describe(ctx context.Context, path string, lim Limits) (contract.Description, error) {
	var out []byte
	_, err := run(ctx, Connector{Path: path}, "describe", nil, lim, func(_ int, line []byte, tooLong bool) bool {
		if tooLong {
			return false
		}
		out = append(append(out, line...), '\n')
		return true
	})
	if err != nil {
		return contract.Description{}, err
	}
	d, err := contract.DecodeDescription(out)
	if err != nil {
		return contract.Description{}, fmt.Errorf("describe: %w: %w", ErrProtocol, err)
	}
	return d, nil
}

// Search runs a search. The listings read are returned even with an error: timeout, output too
// long or non zero code; the error then says the result is incomplete.
func Search(ctx context.Context, c Connector, crit contract.Criteria, lim Limits) (SearchResult, error) {
	if err := crit.Validate(); err != nil {
		return SearchResult{}, fmt.Errorf("criteria refused: %w", err)
	}
	input, err := json.Marshal(crit)
	if err != nil {
		return SearchResult{}, fmt.Errorf("unreadable criteria: %w", err)
	}
	return collect(ctx, c, "search", input, lim)
}

// Get reads one listing by its id. Only code 3 returns ErrNotFound: an empty output, another id
// or a failure say nothing about the listing.
func Get(ctx context.Context, c Connector, id string, lim Limits) (contract.Listing, error) {
	input, err := json.Marshal(contract.GetRequest{ID: id})
	if err != nil {
		return contract.Listing{}, fmt.Errorf("unreadable id: %w", err)
	}
	res, err := collect(ctx, c, "get", input, lim)
	if err != nil {
		return contract.Listing{}, err
	}
	if len(res.Rejected) > 0 {
		r := res.Rejected[0]
		return contract.Listing{}, fmt.Errorf("get: %w: line %d rejected, %s", ErrProtocol, r.Line, r.Reason)
	}
	if len(res.Listings) == 0 {
		return contract.Listing{}, fmt.Errorf("get: %w: no listing returned", ErrProtocol)
	}
	if l := res.Listings[0]; l.ID == id {
		return l, nil
	}
	return contract.Listing{}, fmt.Errorf("get: %w: the listing returned has another id", ErrProtocol)
}

// collect runs op and validates each stdout line as a listing.
func collect(ctx context.Context, c Connector, op string, input []byte, lim Limits) (SearchResult, error) {
	var res SearchResult
	seen := map[string]int{}
	// Rejected lines have the same bound as listings: without it, 8 MiB of short lines would give
	// millions of Rejection. Beyond it, the connector is stopped and the result truncated.
	reject := func(n int, reason string) bool {
		if len(res.Rejected) == lim.MaxListings {
			return false
		}
		res.Rejected = append(res.Rejected, Rejection{Line: n, Reason: reason})
		return true
	}
	stderr, err := run(ctx, c, op, input, lim, func(n int, line []byte, tooLong bool) bool {
		if tooLong {
			return reject(n, fmt.Sprintf("line of more than %d bytes", lim.MaxLineBytes))
		}
		l, err := contract.DecodeListing(line)
		if err != nil {
			return reject(n, err.Error())
		}
		if first, ok := seen[l.ID]; ok {
			return reject(n, fmt.Sprintf("id already received on line %d", first))
		}
		if len(res.Listings) == lim.MaxListings {
			return false
		}
		seen[l.ID] = n
		res.Listings = append(res.Listings, l)
		return true
	})
	res.Stderr = stderr
	res.Truncated = errors.Is(err, ErrOutputLimit)
	return res, err
}

// run starts `path op` and passes each non empty stdout line to onLine, which returns false to
// stop the connector. It returns the stderr excerpt and ErrTimeout, ErrOutputLimit, an
// *ExitError or the parent context's error.
func run(ctx context.Context, c Connector, op string, input []byte, lim Limits, onLine func(n int, line []byte, tooLong bool) bool) (string, error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	ctx, cancel := context.WithTimeoutCause(ctx, lim.Timeout, ErrTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, c.Path, op)
	cmd.Env = environ(c.Env)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	stderr := &capped{max: lim.MaxStderrBytes}
	cmd.Stderr = stderr
	// A group of its own: at the timeout, the processes the connector started die with it, otherwise
	// a grandchild that holds stdout open would survive and keep the read waiting.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = waitDelay
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("%s: %w", op, oserr.Plain(err))
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("%s: cannot start: %w%s", op, oserr.Plain(err), launchHint(err))
	}
	// A process that left the group escapes the stop and may hold stdout open. WaitDelay closes
	// stdout only if stderr is still being read: stdout is therefore closed here, waitDelay after
	// the stop, so that the read and the drain end in every case.
	finished := make(chan struct{})
	defer close(finished)
	defer context.AfterFunc(ctx, func() {
		timer := time.NewTimer(waitDelay)
		defer timer.Stop()
		select {
		case <-timer.C:
			_ = stdout.Close()
		case <-finished:
		}
	})()

	limited, readErr := readLines(stdout, lim, onLine)
	if limited || readErr != nil {
		stop(readErr) // kills the group through cmd.Cancel; the cause says who stopped the connector
		// Drain stdout until the group dies, so that Wait does not close a pipe still being read.
		_, _ = io.Copy(io.Discard, stdout)
	}
	waitErr := cmd.Wait()
	out := stderr.String()

	// The first cause of the stop wins: at the timeout, the read may end on a pipe closed by
	// WaitDelay, and the timeout is what must be reported.
	switch cause := context.Cause(ctx); {
	case limited:
		return out, fmt.Errorf("%s: %w", op, ErrOutputLimit)
	case readErr == nil && waitErr == nil:
		return out, nil
	case errors.Is(cause, ErrTimeout):
		return out, fmt.Errorf("%s: %w after %s", op, ErrTimeout, lim.Timeout)
	case cause != nil && cause != readErr:
		return out, cause // the caller cancelled
	case readErr != nil:
		return out, fmt.Errorf("%s: reading stdout: %w", op, oserr.Plain(readErr))
	}
	var ee *exec.ExitError
	if errors.As(waitErr, &ee) {
		return out, &ExitError{Code: ee.ExitCode(), Stderr: out}
	}
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		return out, fmt.Errorf("%s: stderr still open after the connector exited, held by a process it started", op)
	}
	return out, fmt.Errorf("%s: %w", op, oserr.Plain(waitErr))
}

// launchHint tells the connector author what to fix when the system refuses to start it.
func launchHint(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return ", the connector must be executable (chmod +x)"
	case errors.Is(err, syscall.ENOEXEC):
		return ", a script starts with a #! line"
	}
	return ""
}

// readLines reads stdout line by line within the bounds of lim. An oversized line is read up to
// its newline without being kept. limited says that a bound stopped the read.
func readLines(r io.Reader, lim Limits, onLine func(n int, line []byte, tooLong bool) bool) (limited bool, err error) {
	lr := &io.LimitedReader{R: r, N: lim.MaxOutputBytes + 1}
	br := bufio.NewReaderSize(lr, lim.MaxLineBytes+1)
	for n := 1; ; n++ {
		line, err := br.ReadSlice('\n')
		tooLong := false
		for errors.Is(err, bufio.ErrBufferFull) {
			tooLong = true
			_, err = br.ReadSlice('\n')
		}
		if err == io.EOF && lr.N == 0 {
			return true, nil // the last piece exceeds the allowed output
		}
		if err != nil && err != io.EOF {
			return false, err
		}
		if tooLong || len(bytes.TrimSpace(line)) > 0 {
			if !onLine(n, bytes.TrimSuffix(line, []byte("\n")), tooLong) {
				return true, nil
			}
		}
		if err == io.EOF {
			return false, nil
		}
	}
}

// environ builds the connector's environment: the reserved variables and the ones it declared, if
// they exist. Never nil: a nil Env would inherit the whole environment.
func environ(declared []string) []string {
	env := []string{}
	for _, name := range slices.Concat(contract.ReservedEnv, declared) {
		if v, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+v)
		}
	}
	return env
}

// capped keeps the first bytes of stderr and drops the rest. It always accepts everything: a
// refusal would stop the copy and block the connector on a full pipe.
type capped struct {
	buf []byte
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - len(c.buf); room > 0 {
		c.buf = append(c.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (c *capped) String() string { return strings.ToValidUTF8(string(c.buf), "\uFFFD") }
