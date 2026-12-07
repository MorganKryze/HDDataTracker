package connector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/MorganKryze/HDDataTracker/contract"
	"github.com/MorganKryze/HDDataTracker/internal/runner"
)

const (
	line1 = `{"id":"a-1","title":"WD Red Plus 12TB","url":"https://shop.example/a-1","price":{"amount":18990,"currency":"EUR"},"condition":"new"}`
	line2 = `{"id":"b-2","title":"Seagate IronWolf 8TB","url":"https://shop.example/b-2","price":{"amount":15900,"currency":"EUR"},"condition":"used"}`
	desc  = `{"contract":"1.0","name":"fake","version":"0.1.0","shop":"Test shop","criteria":["query","ship_to","limit"],"limits":{}}`
)

// conforming is a fake connector that follows the contract: each broken case replaces a piece
// of it.
const conforming = `#!/bin/sh
L1='` + line1 + `'
L2='` + line2 + `'
case "$1" in
describe)
  echo '` + desc + `'
  ;;
search)
  cat >/dev/null
  echo "$L1"; echo "$L2"
  ;;
get)
  input=$(cat)
  case "$input" in
  *'"a-1"'*) echo "$L1" ;;
  *'"b-2"'*) echo "$L2" ;;
  *) echo "listing missing" >&2; exit 3 ;;
  esac
  ;;
*)
  exit 2
  ;;
esac
`

var crit = contract.Criteria{Query: "NAS hard drive", ShipTo: "FR", Limit: 5}

func write(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "connector")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// broken replaces old with new in the conforming script, and fails if old is not there: a
// replacement without effect would test the conforming connector.
func broken(t *testing.T, old, new string) string {
	t.Helper()
	if !strings.Contains(conforming, old) {
		t.Fatalf("the conforming script does not contain %q", old)
	}
	return write(t, strings.Replace(conforming, old, new, 1))
}

func names(r Report) string {
	var out []string
	for _, s := range r.Steps {
		out = append(out, s.Name)
	}
	return strings.Join(out, ",")
}

func TestCheckPassesConformingConnector(t *testing.T) {
	r := Check(context.Background(), write(t, conforming), crit)
	if !r.OK() {
		t.Fatalf("conforming connector refused: %+v", r.Steps)
	}
	if got := names(r); got != "describe,search,get,get unknown id" {
		t.Fatalf("steps: %s", got)
	}
}

func TestCheckFailsEachBrokenPart(t *testing.T) {
	// One valid listing first, then more listings than the search admits: the runner stops the
	// connector, and a truncated list is not a conforming search.
	tooMany := fmt.Sprintf(`echo "$L1"; i=0; while [ $i -lt %d ]; do printf '%s\n' $i; i=$((i+1)); done`,
		runner.SearchLimits.MaxListings, strings.Replace(line1, `"a-1"`, `"n-%d"`, 1))
	cases := []struct {
		name, old, new string
		failed         string // name of the failed step, the last of the report
		detail         string
	}{
		{"unreadable describe", "echo '" + desc + "'", "echo 'not json'", "describe", "outside the contract"},
		{"empty search", `echo "$L1"; echo "$L2"`, `:`, "search", "no listing"},
		{"invalid line", `echo "$L1"; echo "$L2"`, `echo "$L1"; echo '{"id":"x"}'; echo "$L2"`, "search", "line 2"},
		{"search with code 1", `echo "$L1"; echo "$L2"`, `echo "$L1"; echo "failure" >&2; exit 1`, "search", `code 1 (error)` + ": " + `"failure\n"`},
		{"unknown id reported with code 1", "exit 3", "exit 1", "get unknown id", "code 1"},
		{"truncated search", `echo "$L1"; echo "$L2"`, tooMany, "search", "output too long"},
		{"get returning another id", `*'"a-1"'*) echo "$L1"`, `*'"a-1"'*) echo "$L2"`, "get", "another id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := Check(context.Background(), broken(t, tc.old, tc.new), crit)
			if r.OK() {
				t.Fatalf("broken connector declared conforming: %+v", r.Steps)
			}
			last := r.Steps[len(r.Steps)-1]
			if last.Name != tc.failed || last.OK {
				t.Fatalf("last step %q (OK %v), want the failure of %q: %+v", last.Name, last.OK, tc.failed, r.Steps)
			}
			for _, s := range r.Steps[:len(r.Steps)-1] {
				if !s.OK {
					t.Fatalf("the report goes on after the failure of %q", s.Name)
				}
			}
			if !strings.Contains(last.Detail, tc.detail) {
				t.Fatalf("detail %q, want %q", last.Detail, tc.detail)
			}
		})
	}
}

func TestCheckCitesAtMostFiveRejectedLines(t *testing.T) {
	bad := strings.Repeat(`echo '{"id":"x"}'; `, 8)
	r := Check(context.Background(), broken(t, `echo "$L1"; echo "$L2"`, bad+`echo "$L1"`), crit)
	last := r.Steps[len(r.Steps)-1]
	if last.Name != "search" || last.OK {
		t.Fatalf("want search to fail: %+v", r.Steps)
	}
	for _, want := range []string{"rejected lines: 8", "line 5:", "... and 3 more"} {
		if !strings.Contains(last.Detail, want) {
			t.Fatalf("detail %q without %q", last.Detail, want)
		}
	}
	if strings.Contains(last.Detail, "line 6") {
		t.Fatalf("more than 5 lines quoted: %q", last.Detail)
	}
}

func TestCheckRefusesRelativePath(t *testing.T) {
	r := Check(context.Background(), "connector", crit)
	if r.OK() || len(r.Steps) != 1 || !strings.Contains(r.Steps[0].Detail, "not absolute") {
		t.Fatalf("relative path accepted: %+v", r.Steps)
	}
}

// waitPID waits for the fake connector to write its pid into file, 6 s at most.
func waitPID(t *testing.T, file string) int {
	t.Helper()
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		raw, _ := os.ReadFile(file)
		if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 0 {
			return pid
		}
	}
	t.Fatalf("the connector did not write its pid into %s", file)
	return 0
}

func TestCheckStopsConnectorWhenContextCancelled(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	path := broken(t, `echo "$L1"; echo "$L2"`, `echo $$ >"`+pidFile+`"; exec sleep 30`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan Report, 1)
	go func() { done <- Check(ctx, path, crit) }()

	pid := waitPID(t, pidFile)
	cancel()
	select {
	case r := <-done:
		if last := r.Steps[len(r.Steps)-1]; last.Name != "search" || last.OK {
			t.Fatalf("want search to fail: %+v", r.Steps)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("Check does not return after the context is cancelled")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("connector %d still alive after the cancellation: %v", pid, err)
	}
}

// A connector is untrusted: it receives the variable it declares, never anyone else's, even under
// its own prefix.
func TestCheckPassesOnlyDeclaredVariables(t *testing.T) {
	t.Setenv("FAKE_KEY", "test-value")
	t.Setenv("FAKE_UNDECLARED", "test-value")
	t.Setenv("GITHUB_TOKEN", "test-value")
	namesFile := filepath.Join(t.TempDir(), "env")
	withEnv := strings.Replace(desc, `"limits"`, `"env":[{"name":"FAKE_KEY","required":true}],"limits"`, 1)
	script := strings.Replace(conforming, "echo '"+desc+"'", "echo '"+withEnv+"'", 1)
	script = strings.Replace(script, "  cat >/dev/null\n", "  cat >/dev/null; env | cut -d= -f1 >\""+namesFile+"\"\n", 1)
	if !strings.Contains(script, namesFile) || !strings.Contains(script, "FAKE_KEY") {
		t.Fatal("the conforming script was not changed")
	}

	if r := Check(context.Background(), write(t, script), crit); !r.OK() {
		t.Fatalf("connector refused: %+v", r.Steps)
	}
	raw, err := os.ReadFile(namesFile)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(string(raw))
	if !slices.Contains(got, "FAKE_KEY") {
		t.Fatalf("FAKE_KEY declared but missing from the environment: %v", got)
	}
	for _, name := range []string{"FAKE_UNDECLARED", "GITHUB_TOKEN"} {
		if slices.Contains(got, name) {
			t.Fatalf("%s passed on without being declared: %v", name, got)
		}
	}
}

func TestReportNamesFailures(t *testing.T) {
	var out bytes.Buffer
	r := Check(context.Background(), broken(t, "exit 3", "exit 1"), crit)
	if err := r.Write(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"describe", "search", "get", "OK", "FAIL", "code 3", "Verdict: does not conform to contract 1.0"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("report without %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if err := Check(context.Background(), write(t, conforming), crit).Write(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "Verdict: conforms to contract 1.0\n") || strings.Contains(out.String(), "FAIL") {
		t.Fatalf("conforming report:\n%s", out.String())
	}
}

func TestEmptyReportIsNotOK(t *testing.T) {
	if (Report{}).OK() {
		t.Fatal("a report without steps is declared conforming")
	}
}

// The report names each declared variable and says whether it is passed on, never its value: whoever
// checks a connector sees which key of their environment goes to it.
func TestCheckNamesDeclaredVariables(t *testing.T) {
	withEnv := strings.Replace(desc, `"limits"`, `"env":[{"name":"FAKE_KEY","required":false},{"name":"FAKE_TOKEN","required":true}],"limits"`, 1)
	path := broken(t, "echo '"+desc+"'", "echo '"+withEnv+"'")
	detail := func(t *testing.T) string {
		t.Helper()
		r := Check(context.Background(), path, crit)
		if len(r.Steps) == 0 || r.Steps[0].Name != "describe" || !r.Steps[0].OK {
			t.Fatalf("describe failed: %+v", r.Steps)
		}
		return r.Steps[0].Detail
	}

	t.Setenv("FAKE_KEY", "secret-value-123")
	t.Setenv("FAKE_TOKEN", "")
	os.Unsetenv("FAKE_TOKEN")
	got := detail(t)
	for _, want := range []string{"FAKE_KEY present (optional)", "FAKE_TOKEN absent (required)"} {
		if !strings.Contains(got, want) {
			t.Errorf("detail %q without %q", got, want)
		}
	}
	// Neither the value nor its length.
	for _, never := range []string{"no key", "secret-value-123", strconv.Itoa(len("secret-value-123"))} {
		if strings.Contains(got, never) {
			t.Errorf("detail %q contains %q", got, never)
		}
	}

	os.Unsetenv("FAKE_KEY")
	if got := detail(t); !strings.Contains(got, "FAKE_KEY absent (optional)") {
		t.Errorf("detail %q without FAKE_KEY absent", got)
	}

	r := Check(context.Background(), write(t, conforming), crit)
	if got := r.Steps[0].Detail; !strings.HasSuffix(got, "contract 1.0, no key") {
		t.Errorf("connector without variables: %q", got)
	}
}
