package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/MorganKryze/HDDataTracker/contract"
)

const (
	line1  = `{"id":"a-1","title":"WD Red Plus 12TB","url":"https://shop.example/a-1","price":{"amount":18990,"currency":"EUR"},"condition":"new"}`
	line2  = `{"id":"b-2","title":"Seagate IronWolf 8TB","url":"https://shop.example/b-2","price":{"amount":15900,"currency":"EUR"},"condition":"used"}`
	descV1 = `{"contract":"1.0","name":"fake","version":"0.1.0","shop":"Test shop","criteria":["query"],"env":[{"name":"FAKE_KEY","required":true}],"limits":{}}`
)

// TestMain also serves as a helper process. Started with leave-group, the test binary leaves the
// connector's process group, like a hostile grandchild, writes its pid and waits 30 s while
// holding the outputs it inherited.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "leave-group" {
		if syscall.Setpgid(0, 0) != nil || os.WriteFile(os.Args[2], []byte(strconv.Itoa(os.Getpid())), 0o644) != nil {
			os.Exit(1)
		}
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fake writes a fake shell connector in a temporary directory. The script sees L1 and L2, two
// valid listings, and DIR, its own directory, to leave there what the test reads back.
func fake(t *testing.T, body string) Connector {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "connector")
	script := "#!/bin/sh\nL1='" + line1 + "'\nL2='" + line2 + "'\nDIR='" + dir + "'\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return Connector{Path: path}
}

// testLimits are small bounds so that every test stays fast. The timeout stays wide: under load,
// macOS sometimes takes more than 2 s to start a script, and only the timeout tests set their own.
func testLimits() Limits {
	return Limits{Timeout: 10 * time.Second, MaxLineBytes: 4096, MaxOutputBytes: 64 << 10, MaxListings: 10, MaxStderrBytes: 256}
}

func readFile(t *testing.T, c Connector, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(filepath.Dir(c.Path), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func ids(ls []contract.Listing) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.ID
	}
	return out
}

func TestSearchReadsValidListings(t *testing.T) {
	c := fake(t, `echo "$L1"; echo "$L2"`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if got := strings.Join(ids(res.Listings), ","); got != "a-1,b-2" {
		t.Fatalf("listings read: %s", got)
	}
	if len(res.Rejected) != 0 || res.Truncated {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Listings[0].Price.Amount != 18990 {
		t.Fatalf("price misread: %+v", res.Listings[0].Price)
	}
}

func TestSearchSendsCriteriaOnStdin(t *testing.T) {
	c := fake(t, `echo "$1" > "$DIR/op"; cat > "$DIR/stdin"; echo "$L1"`)
	crit := contract.Criteria{Query: "NAS hard drive", ShipTo: "FR", Limit: 5}
	if _, err := Search(context.Background(), c, crit, testLimits()); err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if op := readFile(t, c, "op"); op != "search\n" {
		t.Fatalf("operation received: %q", op)
	}
	var got contract.Criteria
	if err := json.Unmarshal([]byte(readFile(t, c, "stdin")), &got); err != nil {
		t.Fatalf("unreadable stdin: %v", err)
	}
	if got.Query != crit.Query || got.ShipTo != "FR" || got.Limit != 5 {
		t.Fatalf("criteria received: %+v", got)
	}
}

func TestSearchRefusesInvalidCriteriaWithoutRunning(t *testing.T) {
	c := fake(t, `touch "$DIR/ran"; echo "$L1"`)
	_, err := Search(context.Background(), c, contract.Criteria{Limit: 5000}, testLimits())
	if err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("invalid criteria accepted: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(c.Path), "ran")); statErr == nil {
		t.Fatal("the connector was started despite invalid criteria")
	}
}

func TestSearchRejectsBadLinesAndKeepsGoodOnes(t *testing.T) {
	c := fake(t, `echo "$L1"
echo '{broken'
echo
echo 'not json'
echo "$L1"
printf '%s\n' '{"id":"c-3","title":"WD\u200bRed","url":"https://shop.example/c-3","price":{"amount":100,"currency":"EUR"},"condition":"new"}'
echo "$L2"`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if got := strings.Join(ids(res.Listings), ","); got != "a-1,b-2" {
		t.Fatalf("listings kept: %s", got)
	}
	if len(res.Rejected) != 4 {
		t.Fatalf("rejected lines: %+v", res.Rejected)
	}
	lines := []int{}
	for _, r := range res.Rejected {
		if r.Reason == "" {
			t.Fatalf("line %d rejected without a reason", r.Line)
		}
		lines = append(lines, r.Line)
	}
	if lines[0] != 2 || lines[1] != 4 || lines[2] != 5 || lines[3] != 6 {
		t.Fatalf("numbers of the rejected lines: %v", lines)
	}
	if !strings.Contains(res.Rejected[2].Reason, "already received") {
		t.Fatalf("duplicate poorly explained: %q", res.Rejected[2].Reason)
	}
}

func TestSearchRejectsOversizedLine(t *testing.T) {
	c := fake(t, `head -c 10000 /dev/zero | tr '\0' a; echo; echo "$L1"`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(res.Rejected) != 1 || res.Rejected[0].Line != 1 {
		t.Fatalf("oversized line not rejected: %+v", res.Rejected)
	}
	if len(res.Listings) != 1 || res.Listings[0].ID != "a-1" {
		t.Fatalf("listing after the oversized line lost: %+v", res.Listings)
	}
}

func TestSearchLineLimitIsExact(t *testing.T) {
	lim := testLimits()
	// Spaces after the opening brace bring each listing to the wanted size, newline not included.
	pad := func(line string, size int) string { return "{" + strings.Repeat(" ", size-len(line)) + line[1:] }
	atLimit, overLimit := pad(line1, lim.MaxLineBytes), pad(line2, lim.MaxLineBytes+1)
	c := fake(t, `printf '%s\n' '`+atLimit+`' '`+overLimit+`'`)
	res, err := Search(context.Background(), c, contract.Criteria{}, lim)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(res.Listings) != 1 || res.Listings[0].ID != "a-1" {
		t.Fatalf("listings kept: %v, want a-1 alone (line of %d bytes)", ids(res.Listings), lim.MaxLineBytes)
	}
	if len(res.Rejected) != 1 || res.Rejected[0].Line != 2 {
		t.Fatalf("line of %d bytes not rejected: %+v", lim.MaxLineBytes+1, res.Rejected)
	}
}

func TestSearchStopsEndlessOutput(t *testing.T) {
	c := fake(t, `echo "$L1"; while :; do echo "$L2"; done`)
	// A long timeout: only the stop at the bound can return before 5 s.
	lim := testLimits()
	lim.Timeout = 30 * time.Second
	start := time.Now()
	res, err := Search(context.Background(), c, contract.Criteria{}, lim)
	if !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("want ErrOutputLimit, got %v", err)
	}
	if !res.Truncated {
		t.Fatal("result not marked truncated")
	}
	if len(res.Listings) != 2 {
		t.Fatalf("listings read before the stop lost: %v", ids(res.Listings))
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("stop too slow: %s", d)
	}
}

func TestSearchStopsTooManyListings(t *testing.T) {
	c := fake(t, `i=0
while [ $i -lt 50 ]; do
  echo "{\"id\":\"n-$i\",\"title\":\"Drive $i\",\"url\":\"https://shop.example/$i\",\"price\":{\"amount\":100,\"currency\":\"EUR\"},\"condition\":\"new\"}"
  i=$((i+1))
done`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("want ErrOutputLimit, got %v", err)
	}
	if len(res.Listings) != 10 || !res.Truncated {
		t.Fatalf("want 10 listings and truncated, got %d, truncated %v", len(res.Listings), res.Truncated)
	}
}

func TestSearchStopsEndlessRejectedLines(t *testing.T) {
	c := fake(t, `echo "$L1"; while :; do echo x; done`)
	lim := testLimits()
	lim.Timeout = 30 * time.Second
	start := time.Now()
	res, err := Search(context.Background(), c, contract.Criteria{}, lim)
	if !errors.Is(err, ErrOutputLimit) || !res.Truncated {
		t.Fatalf("want ErrOutputLimit and truncated, got %v, truncated %v", err, res.Truncated)
	}
	if len(res.Rejected) != lim.MaxListings {
		t.Fatalf("rejected lines kept: %d, want %d", len(res.Rejected), lim.MaxListings)
	}
	if len(res.Listings) != 1 || res.Listings[0].ID != "a-1" {
		t.Fatalf("listing read before the stop lost: %+v", res.Listings)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("stop too slow: %s", d)
	}
}

// timeoutUnderTest is the timeout of the tests that measure it. It leaves the script time to write
// its first listing: under load, macOS takes more than 1.5 s to start it.
const timeoutUnderTest = 5 * time.Second

func TestSearchTimeoutKillsProcessGroup(t *testing.T) {
	c := fake(t, `echo "$L1"; sleep 30 & echo $! > "$DIR/pid"; wait`)
	lim := testLimits()
	lim.Timeout = timeoutUnderTest
	start := time.Now()
	res, err := Search(context.Background(), c, contract.Criteria{}, lim)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("want ErrTimeout, got %v", err)
	}
	if d := time.Since(start); d > timeoutUnderTest+4500*time.Millisecond {
		t.Fatalf("return too slow: %s", d)
	}
	if len(res.Listings) != 1 || res.Listings[0].ID != "a-1" {
		t.Fatalf("listing read before the timeout lost: %+v", res.Listings)
	}
	pid, convErr := strconv.Atoi(strings.TrimSpace(readFile(t, c, "pid")))
	if convErr != nil {
		t.Fatal(convErr)
	}
	deadline := time.Now().Add(2 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("grandchild %d survives the timeout", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A grandchild that left the group escapes the stop; it must neither block the search nor change
// the error returned.
func TestTimeoutWithGrandchildOutsideGroup(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"holds stdout and stderr": "",
		"holds only stdout":       " 2>/dev/null",
	}
	for name, redirect := range cases {
		t.Run(name, func(t *testing.T) {
			c := fake(t, `echo "$L1"; '`+bin+`' leave-group "$DIR/pid"`+redirect+` & wait`)
			t.Cleanup(func() {
				if b, err := os.ReadFile(filepath.Join(filepath.Dir(c.Path), "pid")); err == nil {
					if pid, err := strconv.Atoi(string(b)); err == nil {
						_ = syscall.Kill(pid, syscall.SIGKILL)
					}
				}
			})
			lim := testLimits()
			lim.Timeout = timeoutUnderTest
			type result struct {
				res SearchResult
				err error
			}
			done := make(chan result, 1)
			go func() {
				res, err := Search(context.Background(), c, contract.Criteria{}, lim)
				done <- result{res, err}
			}()
			select {
			case r := <-done:
				if !errors.Is(r.err, ErrTimeout) {
					t.Fatalf("want ErrTimeout, got %v", r.err)
				}
				if len(r.res.Listings) != 1 || r.res.Listings[0].ID != "a-1" {
					t.Fatalf("listing read before the timeout lost: %+v", r.res.Listings)
				}
			case <-time.After(timeoutUnderTest + 4500*time.Millisecond):
				t.Fatalf("search still blocked %s after the start", timeoutUnderTest+4500*time.Millisecond)
			}
		})
	}
}

func TestStderrIsBoundedAndDrained(t *testing.T) {
	c := fake(t, `head -c 1000000 /dev/zero | tr '\0' x >&2; echo "$L1"`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(res.Listings) != 1 {
		t.Fatalf("listing lost behind stderr: %+v", res.Listings)
	}
	if len(res.Stderr) != 256 {
		t.Fatalf("stderr kept: %d bytes, want 256", len(res.Stderr))
	}
}

func TestExitCodesMapToErrors(t *testing.T) {
	want := map[int]error{1: nil, 2: ErrBadInput, 3: ErrNotFound, 4: ErrRateLimited, 5: ErrNotConfigured}
	sentinels := []error{ErrBadInput, ErrNotFound, ErrRateLimited, ErrNotConfigured, ErrTimeout, ErrOutputLimit, ErrProtocol}
	for code := 1; code <= 5; code++ {
		c := fake(t, `echo "failure $1" >&2; exit `+strconv.Itoa(code))
		_, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
		var ee *ExitError
		if !errors.As(err, &ee) || ee.Code != code {
			t.Fatalf("code %d: error %v", code, err)
		}
		if !strings.Contains(ee.Stderr, "failure search") || !strings.Contains(err.Error(), "failure search") {
			t.Fatalf("code %d: stderr not quoted: %q", code, err.Error())
		}
		if !strings.Contains(err.Error(), strconv.Itoa(code)) {
			t.Fatalf("code %d: message without the code: %q", code, err.Error())
		}
		for _, s := range sentinels {
			if errors.Is(err, s) != (s == want[code]) {
				t.Fatalf("code %d: errors.Is(%v) = %v", code, s, errors.Is(err, s))
			}
		}
	}
}

func TestEnvIsMinimal(t *testing.T) {
	t.Setenv("OTHER_SECRET", "x")
	t.Setenv("FAKE_KEY", "x")
	c := fake(t, `env | cut -d= -f1 > "$DIR/env-$1"
case "$1" in
describe) echo '`+descV1+`' ;;
search) echo "$L1" ;;
esac`)
	d, err := Describe(context.Background(), c.Path, testLimits())
	if err != nil {
		t.Fatalf("describe failed: %v", err)
	}
	c.Env = []string{d.Env[0].Name}
	if _, err := Search(context.Background(), c, contract.Criteria{}, testLimits()); err != nil {
		t.Fatalf("search failed: %v", err)
	}
	names := func(op string) []string { return strings.Fields(readFile(t, c, "env-"+op)) }
	has := func(list []string, name string) bool {
		for _, n := range list {
			if n == name {
				return true
			}
		}
		return false
	}
	describeEnv, searchEnv := names("describe"), names("search")
	for _, list := range [][]string{describeEnv, searchEnv} {
		if has(list, "OTHER_SECRET") {
			t.Fatalf("undeclared variable passed on: %v", list)
		}
		if !has(list, "PATH") {
			t.Fatalf("PATH missing: %v", list)
		}
	}
	if has(describeEnv, "FAKE_KEY") {
		t.Fatalf("describe received the key: %v", describeEnv)
	}
	if !has(searchEnv, "FAKE_KEY") {
		t.Fatalf("search did not receive the declared key: %v", searchEnv)
	}
}

func TestDescribe(t *testing.T) {
	c := fake(t, `echo '`+descV1+`'`)
	d, err := Describe(context.Background(), c.Path, testLimits())
	if err != nil {
		t.Fatalf("describe v1 refused: %v", err)
	}
	if d.Name != "fake" || d.Contract != "1.0" || len(d.Env) != 1 {
		t.Fatalf("description misread: %+v", d)
	}

	c = fake(t, `echo '`+strings.Replace(descV1, `"1.0"`, `"2.0"`, 1)+`'`)
	if _, err := Describe(context.Background(), c.Path, testLimits()); !errors.Is(err, ErrProtocol) {
		t.Fatalf("describe v2: want ErrProtocol, got %v", err)
	}
}

func TestGet(t *testing.T) {
	c := fake(t, `echo "$1" > "$DIR/op"; cat > "$DIR/stdin"; echo "$L1"`)
	l, err := Get(context.Background(), c, "a-1", testLimits())
	if err != nil || l.ID != "a-1" {
		t.Fatalf("read by id: %+v, %v", l, err)
	}
	if op := readFile(t, c, "op"); op != "get\n" {
		t.Fatalf("operation received: %q", op)
	}
	var req contract.GetRequest
	if err := json.Unmarshal([]byte(readFile(t, c, "stdin")), &req); err != nil || req.ID != "a-1" {
		t.Fatalf("stdin received: %q, %v", readFile(t, c, "stdin"), err)
	}

	c = fake(t, `exit 3`)
	if _, err := Get(context.Background(), c, "a-1", testLimits()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("code 3: want ErrNotFound, got %v", err)
	}

	for name, body := range map[string]string{
		"different id": `echo "$L2"`,
		"empty output": `exit 0`,
	} {
		c = fake(t, body)
		_, err := Get(context.Background(), c, "a-1", testLimits())
		if !errors.Is(err, ErrProtocol) || errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: want ErrProtocol without ErrNotFound, got %v", name, err)
		}
	}
}

// The production bounds are the ones the contract announces to connector authors: raising them
// must turn a test red, not go unnoticed.
func TestDefaultLimitsMatchTheContract(t *testing.T) {
	cases := map[string]struct{ got, want Limits }{
		"describe": {DescribeLimits, Limits{Timeout: 10 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxListings: 1, MaxStderrBytes: 8 << 10}},
		"search":   {SearchLimits, Limits{Timeout: 60 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 8 << 20, MaxListings: 1000, MaxStderrBytes: 8 << 10}},
		"get":      {GetLimits, Limits{Timeout: 20 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxListings: 1, MaxStderrBytes: 8 << 10}},
	}
	for op, c := range cases {
		if c.got != c.want {
			t.Errorf("bounds of %s: %+v, want %+v", op, c.got, c.want)
		}
	}
}

// A connector that cannot be started is reported in plain words, with what its author fixes: the
// text of fork/exec must not reach the report.
func TestLaunchErrorsArePlain(t *testing.T) {
	dir := t.TempDir()
	notExec := filepath.Join(dir, "not-exec")
	noShebang := filepath.Join(dir, "no-shebang")
	if os.WriteFile(notExec, []byte("#!/bin/sh\necho x\n"), 0o644) != nil || os.WriteFile(noShebang, []byte("echo x\n"), 0o755) != nil {
		t.Fatal("writing the fake connectors")
	}
	cases := []struct{ name, path, want string }{
		{"missing", filepath.Join(dir, "nope"), "file not found"},
		{"not executable", notExec, "access denied, the connector must be executable (chmod +x)"},
		{"script without a #! line", noShebang, "unknown executable format, a script starts with a #! line"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Describe(context.Background(), c.path, testLimits())
			if err == nil {
				t.Fatal("connector wrongly started")
			}
			if msg := err.Error(); !strings.Contains(msg, "describe: cannot start: "+c.want) {
				t.Errorf("reason %q, want %q", msg, c.want)
			}
			for _, raw := range []string{"fork/exec", "no such file", "permission denied", "exec format error"} {
				if strings.Contains(err.Error(), raw) {
					t.Errorf("reason copies the system text (%q): %q", raw, err.Error())
				}
			}
		})
	}
}

// A process started by the connector that holds stderr open after its exit makes WaitDelay
// expire: the reason says so in plain words.
func TestOutputHeldOpenAfterExitIsReportedPlainly(t *testing.T) {
	c := fake(t, `echo "$L1"; sleep 3 >/dev/null &`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if err == nil {
		t.Fatal("error output held open not reported")
	}
	if msg := err.Error(); !strings.Contains(msg, "search: stderr still open after the connector exited") || strings.Contains(msg, "WaitDelay") {
		t.Errorf("reason %q", msg)
	}
	if len(res.Listings) != 1 {
		t.Errorf("listing read lost: %+v", res.Listings)
	}
}
