// Package connector checks that a connector follows the contract end to end: describe, a search,
// the read by id and the report of a listing that cannot be found.
package connector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/MorganKryze/HDDataTracker/contract"
	"github.com/MorganKryze/HDDataTracker/internal/runner"
)

// absentID is an id no shop should know: get must answer with code 3.
const absentID = "hddatatracker-check-absent"

// maxCited bounds the rejected lines quoted in the report; the others are only counted.
const maxCited = 5

// Step is one step of the check.
type Step struct {
	Name   string
	OK     bool
	Detail string
}

// Report gathers the steps run, up to and including the first failed one.
type Report struct {
	Steps []Step
}

// OK says whether the connector conforms: at least one step, and all of them pass.
func (r Report) OK() bool {
	for _, s := range r.Steps {
		if !s.OK {
			return false
		}
	}
	return len(r.Steps) > 0
}

// Write writes the report, one line per step then the verdict. The text that came from the
// connector is already escaped: the target output is a terminal, never HTML.
func (r Report) Write(w io.Writer) error {
	for _, s := range r.Steps {
		mark := "OK"
		if !s.OK {
			mark = "FAIL"
		}
		if _, err := fmt.Fprintf(w, "%-15s %-6s %s\n", s.Name, mark, s.Detail); err != nil {
			return err
		}
	}
	verdict := "conforms to"
	if !r.OK() {
		verdict = "does not conform to"
	}
	_, err := fmt.Fprintf(w, "Verdict: %s contract %s\n", verdict, contract.Version)
	return err
}

func (r *Report) add(name string, ok bool, detail string) bool {
	r.Steps = append(r.Steps, Step{Name: name, OK: ok, Detail: detail})
	return ok
}

// Check runs the connector with the runner's bounds and stops at the first failed step.
func Check(ctx context.Context, path string, crit contract.Criteria) Report {
	var r Report
	// A relative path without a slash would be looked up in PATH: another program would run.
	if !filepath.IsAbs(path) {
		r.add("describe", false, fmt.Sprintf("path %q is not absolute", path))
		return r
	}
	d, err := runner.Describe(ctx, path, runner.DescribeLimits)
	if err != nil {
		r.add("describe", false, err.Error())
		return r
	}
	r.add("describe", true, describeDetail(d))

	c := runner.Connector{Path: path}
	for _, e := range d.Env {
		c.Env = append(c.Env, e.Name)
	}
	res, err := runner.Search(ctx, c, crit, runner.SearchLimits)
	switch {
	case err != nil:
		r.add("search", false, err.Error()+rejected(res.Rejected))
		return r
	case len(res.Rejected) > 0:
		r.add("search", false, fmt.Sprintf("valid listings: %d, rejected lines: %d%s", len(res.Listings), len(res.Rejected), rejected(res.Rejected)))
		return r
	case len(res.Listings) == 0:
		r.add("search", false, "no listing returned, the read by id cannot be checked: widen the criteria with --criteria")
		return r
	}
	r.add("search", true, fmt.Sprintf("valid listings: %d", len(res.Listings)))

	id := res.Listings[0].ID
	if _, err := runner.Get(ctx, c, id, runner.GetLimits); err != nil {
		r.add("get", false, fmt.Sprintf("reading %q: %v", id, err))
		return r
	}
	r.add("get", true, fmt.Sprintf("reading %q", id))

	_, err = runner.Get(ctx, c, absentID, runner.GetLimits)
	switch {
	case errors.Is(err, runner.ErrNotFound):
		r.add("get unknown id", true, "code 3 received")
	case err == nil:
		r.add("get unknown id", false, fmt.Sprintf("expected code 3, got a listing %q", absentID))
	default:
		r.add("get unknown id", false, fmt.Sprintf("expected code 3, %v", err))
	}
	return r
}

// describeDetail names each declared variable and says whether it will be passed on, never its
// value or length: whoever checks a connector sees which key of their environment goes to it.
func describeDetail(d contract.Description) string {
	vars := "no key"
	if len(d.Env) > 0 {
		parts := make([]string, len(d.Env))
		for i, e := range d.Env {
			state, need := "absent", "optional"
			if _, ok := os.LookupEnv(e.Name); ok {
				state = "present"
			}
			if e.Required {
				need = "required"
			}
			parts[i] = fmt.Sprintf("%s %s (%s)", e.Name, state, need)
		}
		vars = "variables: " + strings.Join(parts, ", ")
	}
	return fmt.Sprintf("%s %s, shop %q, contract %s, %s", d.Name, d.Version, d.Shop, d.Contract, vars)
}

// rejected quotes the first rejected lines, one per report line, under the detail.
func rejected(rs []runner.Rejection) string {
	var b strings.Builder
	for i, rj := range rs {
		if i == maxCited {
			fmt.Fprintf(&b, "\n%23s... and %d more", "", len(rs)-maxCited)
			break
		}
		fmt.Fprintf(&b, "\n%23sline %d: %s", "", rj.Line, rj.Reason)
	}
	return b.String()
}
