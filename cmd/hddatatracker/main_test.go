package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	line1 = `{"id":"a-1","title":"WD Red Plus 12TB","url":"https://shop.example/a-1","price":{"amount":18990,"currency":"EUR"},"condition":"new"}`
	desc  = `{"contract":"1.0","name":"fake","version":"0.1.0","shop":"Test shop","criteria":["query"],"limits":{}}`
)

// fakeConnector writes a fake connector in dir. With absentCode at 3 it follows the contract; it
// records the criteria received in criteria.json.
func fakeConnector(t *testing.T, dir, absentCode string) string {
	t.Helper()
	script := `#!/bin/sh
L1='` + line1 + `'
case "$1" in
describe) echo '` + desc + `' ;;
search) cat >"` + filepath.Join(dir, "criteria.json") + `"; echo "$L1" ;;
get)
  case "$(cat)" in
  *'"a-1"'*) echo "$L1" ;;
  *) exit ` + absentCode + ` ;;
  esac
  ;;
esac
`
	path := filepath.Join(dir, "connector")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func run(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = execute(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersionPrintsContract(t *testing.T) {
	code, out, _ := run("version")
	if code != 0 || out != "hddatatracker dev (contract 1.0)\n" {
		t.Fatalf("code %d, output %q", code, out)
	}
}

func TestResolveVersion(t *testing.T) {
	installed := &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}}
	cases := []struct {
		name    string
		stamped string
		info    *debug.BuildInfo
		ok      bool
		want    string
	}{
		{"stamped at build", "0.2.0", installed, true, "0.2.0"},
		{"go install of a tag, without the v", "dev", installed, true, "0.1.0"},
		{"local build without VCS", "dev", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true, "dev"},
		{"empty module version", "dev", &debug.BuildInfo{}, true, "dev"},
		{"without build info", "dev", nil, false, "dev"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveVersion(c.stamped, c.info, c.ok); got != c.want {
				t.Fatalf("resolveVersion = %q, want %q", got, c.want)
			}
		})
	}
}

// TestLdflagsVersion builds the binary like make dist and checks that -X reaches the variable: a
// rename or a non constant initializer would leave it at "dev" without error.
func TestLdflagsVersion(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	bin := filepath.Join(t.TempDir(), "hddatatracker")
	build := exec.Command("go", "build", "-ldflags", "-X main.version=9.8.7", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(out); got != "hddatatracker 9.8.7 (contract 1.0)\n" {
		t.Fatalf("output %q", got)
	}
}

func TestConnectorCheckExitCode(t *testing.T) {
	t.Run("conforming connector", func(t *testing.T) {
		dir := t.TempDir()
		code, out, errOut := run("connector", "check", fakeConnector(t, dir, "3"))
		if code != 0 || !strings.Contains(out, "Verdict: conforms") || errOut != "" {
			t.Fatalf("code %d\nstdout: %s\nstderr: %s", code, out, errOut)
		}
		got, err := os.ReadFile(filepath.Join(dir, "criteria.json"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != `{"query":"NAS hard drive","ship_to":"FR","limit":5}` {
			t.Fatalf("default criteria: %s", got)
		}
	})

	t.Run("broken connector", func(t *testing.T) {
		code, out, errOut := run("connector", "check", fakeConnector(t, t.TempDir(), "1"))
		if code == 0 || !strings.Contains(out, "FAIL") {
			t.Fatalf("code %d\nstdout: %s", code, out)
		}
		// The report already says "does not conform": stderr does not repeat it.
		if errOut != "" {
			t.Fatalf("stderr: %q", errOut)
		}
	})

	t.Run("relative path resolved from the current directory", func(t *testing.T) {
		dir := t.TempDir()
		fakeConnector(t, dir, "3")
		t.Chdir(dir)
		if code, out, errOut := run("connector", "check", "connector"); code != 0 {
			t.Fatalf("code %d\nstdout: %s\nstderr: %s", code, out, errOut)
		}
	})

	t.Run("missing path", func(t *testing.T) {
		code, out, errOut := run("connector", "check")
		if code == 0 || out != "" || !strings.Contains(errOut, "connector path") {
			t.Fatalf("code %d\nstdout: %s\nstderr: %s", code, out, errOut)
		}
	})

	// A typo in a Makefile or a CI must not pass for a successful check.
	t.Run("unknown subcommand", func(t *testing.T) {
		code, out, errOut := run("connector", "chek", fakeConnector(t, t.TempDir(), "3"))
		if code != 1 || out != "" || !strings.HasPrefix(errOut, "Error: ") || !strings.Contains(errOut, `"chek"`) {
			t.Fatalf("code %d\nstdout: %s\nstderr: %s", code, out, errOut)
		}
	})

	t.Run("group without subcommand", func(t *testing.T) {
		code, out, errOut := run("connector")
		if code != 0 || !strings.Contains(out, "check") || errOut != "" {
			t.Fatalf("code %d\nstdout: %s\nstderr: %s", code, out, errOut)
		}
	})

	t.Run("criteria given", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(t.TempDir(), "criteria.json")
		if err := os.WriteFile(file, []byte(`{"query":"ironwolf","limit":2}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if code, out, errOut := run("connector", "check", fakeConnector(t, dir, "3"), "--criteria", file); code != 0 {
			t.Fatalf("code %d\nstdout: %s\nstderr: %s", code, out, errOut)
		}
		got, err := os.ReadFile(filepath.Join(dir, "criteria.json"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != `{"query":"ironwolf","limit":2}` {
			t.Fatalf("criteria sent: %s", got)
		}
	})

	for _, tc := range []struct{ name, criteria, want string }{
		{"limit outside the contract", `{"limit":5000}`, "limit"},
		{"unknown key", `{"limt":5}`, "limt"},
		{"truncated json", `{"limit":`, "incomplete JSON"},
		{"limit as text", `{"limit":"5"}`, "field limit"},
		{"null", `null`, "null instead of an object"},
	} {
		t.Run("criteria refused, "+tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "criteria.json")
			if err := os.WriteFile(file, []byte(tc.criteria), 0o644); err != nil {
				t.Fatal(err)
			}
			code, out, errOut := run("connector", "check", fakeConnector(t, t.TempDir(), "3"), "--criteria", file)
			if code == 0 || out != "" || !strings.Contains(errOut, tc.want) || !strings.HasPrefix(errOut, "Error: ") {
				t.Fatalf("code %d\nstdout: %s\nstderr: %s", code, out, errOut)
			}
			assertEnglish(t, out+errOut)
		})
	}

	t.Run("missing criteria file", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "absent.json")
		code, out, errOut := run("connector", "check", fakeConnector(t, t.TempDir(), "3"), "--criteria", missing)
		if code != 1 || out != "" || !strings.Contains(errOut, "file not found") {
			t.Fatalf("code %d\nstdout: %s\nstderr: %s", code, out, errOut)
		}
		assertEnglish(t, out+errOut)
	})
}

// frenchMarks are letters, quotes and spaces of French typography: none belongs in an output.
var frenchMarks = regexp.MustCompile("[\u00e0\u00e2\u00e7\u00e8-\u00eb\u00ee\u00ef\u00f4\u00f9\u00fb\u00fc\u00ff\u0153\u00e6\u00ab\u00bb\u00a0\u202f]")

// assertEnglish fails if a CLI output holds French, or raw text from cobra, pflag, encoding/json
// or the system: their defaults are replaced so that every message reads the same way.
func assertEnglish(t *testing.T, output string) {
	t.Helper()
	if m := frenchMarks.FindString(output); m != "" {
		t.Errorf("French mark %q in the output:\n%s", m, output)
	}
	for _, word := range []string{" le ", " la ", " les ", " des ", " une ", " est ", " pour ", " du ", "Erreur", "commande", "fichier", "connecteur", "Utilisation"} {
		if strings.Contains(output, word) {
			t.Errorf("French word %q in the output:\n%s", word, output)
		}
	}
	for _, raw := range []string{
		`for "hddatatracker`, "unknown flag", "unknown shorthand flag", "Flags:", "help for", "Did you mean",
		"Available Commands", "[flags]", "[command]", "for more information", "Help about", "flag needs",
		"json: cannot", "cannot unmarshal", "Go struct", "no such file", "permission denied", "exec format error", "fork/exec",
		"invalid argument", "invalid character", "unexpected",
	} {
		if strings.Contains(output, raw) {
			t.Errorf("raw library text %q in the output:\n%s", raw, output)
		}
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

// The connector runs in its own process group: the signal received by the CLI must stop it,
// otherwise it survives orphaned and without a timeout. An interruption says nothing about the
// connector: no verdict, and code 130 tells it apart from a connector that does not conform.
func TestSignalStopsConnector(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT} {
		t.Run(sig.String(), func(t *testing.T) {
			dir := t.TempDir()
			pidFile := filepath.Join(dir, "pid")
			path := filepath.Join(dir, "connector")
			script := `#!/bin/sh
case "$1" in
describe) echo '` + desc + `' ;;
search) echo $$ >"` + pidFile + `"; exec sleep 30 ;;
esac
`
			if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			type result struct {
				code        int
				out, errOut string
			}
			done := make(chan result, 1)
			go func() {
				code, out, errOut := run("connector", "check", path)
				done <- result{code, out, errOut}
			}()

			// The written pid proves that execute is already running: the signal comes after it subscribed.
			pid := waitPID(t, pidFile)
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			select {
			case r := <-done:
				if r.code != 130 {
					t.Errorf("code %d after %v, want 130", r.code, sig)
				}
				if r.out != "" {
					t.Errorf("stdout after %v: %q", sig, r.out)
				}
				if !strings.Contains(r.errOut, "check interrupted") || strings.Contains(r.errOut, "signal received") {
					t.Errorf("stderr after %v: %q", sig, r.errOut)
				}
			case <-time.After(6 * time.Second):
				t.Fatalf("the command does not return after %v", sig)
			}
			if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
				t.Fatalf("connector %d still alive after %v: %v", pid, sig, err)
			}
		})
	}
}

// Help, options, unknown commands and connectors that cannot start: everything the CLI writes is
// in English, in its own words rather than the raw text of cobra or the system.
func TestCLISpeaksEnglish(t *testing.T) {
	dir := t.TempDir()
	good := fakeConnector(t, dir, "3")
	notExec := filepath.Join(dir, "not-exec")
	if err := os.WriteFile(notExec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		code int
		want string
	}{
		{"mistyped command", []string{"conector", "check", good}, 1, `unknown command "conector", did you mean "connector"?`},
		{"unknown command", []string{"zzz"}, 1, `unknown command "zzz"`},
		{"option without value", []string{"connector", "check", good, "--criteria"}, 1, "option --criteria needs a value"},
		{"unknown option", []string{"connector", "check", good, "--bogus"}, 1, "unknown option --bogus"},
		{"unknown short option", []string{"-x"}, 1, "unknown option -x"},
		{"extra argument for version", []string{"version", "extra"}, 1, `extra argument "extra"`},
		{"help on an unknown topic", []string{"help", "conector"}, 1, `unknown command "conector"`},
		{"missing connector", []string{"connector", "check", filepath.Join(dir, "nope")}, 1, "cannot start: file not found"},
		{"connector not executable", []string{"connector", "check", notExec}, 1, "chmod +x"},
		{"root help", []string{"--help"}, 0, "Commands:"},
		{"short help", []string{"-h"}, 0, "Usage:"},
		{"root without command", nil, 0, "Usage:"},
		{"check help", []string{"connector", "check", "--help"}, 0, "--criteria file"},
		{"help command", []string{"help", "connector"}, 0, "check"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, out, errOut := run(c.args...)
			if code != c.code || !strings.Contains(out+errOut, c.want) {
				t.Fatalf("code %d, want %d and %q\nstdout: %s\nstderr: %s", code, c.code, c.want, out, errOut)
			}
			assertEnglish(t, out+errOut)
		})
	}
}
