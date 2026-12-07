// Package hddatatracker has only these tests: they hold the Makefile recipes that the CI, the
// release and the hand-run eBay proof rely on. check-templates must check both templates; test-real
// must stop without a key and never show a value. Without them, a cut down recipe would pass the
// gate green.
package hddatatracker

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// recipe returns the commands of the rule target, as written in the Makefile.
func recipe(t *testing.T, makefile, target string) []string {
	t.Helper()
	var cmds []string
	in := false
	for line := range strings.SplitSeq(makefile, "\n") {
		switch {
		case strings.HasPrefix(line, target+":"):
			in = true
		case in && strings.HasPrefix(line, "\t"):
			cmds = append(cmds, strings.TrimSpace(line))
		case in:
			return cmds
		}
	}
	if !in {
		t.Fatalf("rule %s missing from the Makefile", target)
	}
	return cmds
}

func TestCheckTemplatesChecksBothTemplates(t *testing.T) {
	data, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	cmds := recipe(t, string(data), "check-templates")
	for _, want := range []string{
		"go build -o bin/template-go ./connectors/template-go",
		"./bin/hddatatracker connector check ./bin/template-go",
		"./bin/hddatatracker connector check ./connectors/template-python/connector.py",
	} {
		if !slices.Contains(cmds, want) {
			t.Errorf("check-templates no longer runs %q; recipe:\n%s", want, strings.Join(cmds, "\n"))
		}
	}
}

// TestEbayDemoChecksTheDemoBuildAgainstTheFakeServer pins the make ebay-demo recipe: the connector
// built with the ebaydemo tag, checked by the CLI behind the fake eBay. The recipe sets no
// credentials: the demo build has its own, fixed ones.
func TestEbayDemoChecksTheDemoBuildAgainstTheFakeServer(t *testing.T) {
	data, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	cmds := recipe(t, string(data), "ebay-demo")
	want := []string{
		"go build -tags ebaydemo -o bin/ebay-demo ./connectors/ebay",
		"go build -o bin/fakeebay ./connectors/ebay/fakeebay",
		"./bin/fakeebay ./bin/hddatatracker connector check ./bin/ebay-demo",
	}
	if !slices.Equal(cmds, want) {
		t.Errorf("ebay-demo recipe:\n%s\nexpected:\n%s", strings.Join(cmds, "\n"), strings.Join(want, "\n"))
	}
}

func TestCIRunsCheckTemplates(t *testing.T) {
	data, err := os.ReadFile(".github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "- run: make check-templates\n") {
		t.Error("the CI no longer runs make check-templates: the CLI would no longer check the templates")
	}
}

// TestDistInjectsVersion holds the dist recipe to the four released platforms and to the version
// stamp: without -X main.version, every released binary would call itself "dev".
func TestDistInjectsVersion(t *testing.T) {
	data, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	makefile := string(data)
	if !strings.Contains(makefile, "PLATFORMS := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64\n") {
		t.Error("PLATFORMS no longer lists darwin and linux, on amd64 and arm64")
	}
	cmds := strings.Join(recipe(t, makefile, "dist"), "\n")
	for _, want := range []string{"-X main.version=$(VERSION)", "CGO_ENABLED=0", "-trimpath", "shasum -a 256 hddatatracker-* > SHA256SUMS"} {
		if !strings.Contains(cmds, want) {
			t.Errorf("the dist recipe no longer contains %q; recipe:\n%s", want, cmds)
		}
	}
}

// TestReleaseBuildsWithMakeDist keeps a single build recipe: the release workflow goes through
// make dist and takes its notes from the CHANGELOG.
func TestReleaseBuildsWithMakeDist(t *testing.T) {
	data, err := os.ReadFile(".github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	wf := string(data)
	for _, want := range []string{
		`make dist VERSION="${TAG#v}"`,
		`go run ./scripts/release-notes "${TAG#v}"`,
		"--notes-file release/notes.md",
		"actions/attest-build-provenance@",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("the release workflow no longer contains %q", want)
		}
	}
}

// TestCIWorkflowsNeverRunTheRealProof reads every workflow: the real proof calls the eBay API with
// the key, so it runs by hand only.
func TestCIWorkflowsNeverRunTheRealProof(t *testing.T) {
	files, err := filepath.Glob(".github/workflows/*")
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflow found: %v", err)
	}
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []string{"test-real", "tags real", "tags=real"} {
			if strings.Contains(string(data), banned) {
				t.Errorf("%s holds %q: the real proof must never run in CI", name, banned)
			}
		}
	}
}

// TestRealProofStopsWithoutKeyAndHidesValues runs the make test-real guard with at least one
// variable empty. The Makefile never gets the real key: the EBAY_* variables of the environment
// are removed and a sentinel value replaces them. -o build skips the build: only the guard counts.
func TestRealProofStopsWithoutKeyAndHidesValues(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Fatalf("make not found: the test-real guard cannot be checked: %v", err)
	}
	const sentinel = "sentinel-value-never-shown"
	base := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return strings.HasPrefix(name, "EBAY_") || slices.Contains([]string{"MAKEFLAGS", "MFLAGS", "MAKELEVEL"}, name)
	})
	for _, tc := range []struct {
		name  string
		extra []string
		want  string
	}{
		{"no variable", nil, "EBAY_CLIENT_ID length 0, EBAY_CLIENT_SECRET length 0"},
		{"id only", []string{"EBAY_CLIENT_ID=" + sentinel}, "EBAY_CLIENT_ID length 26, EBAY_CLIENT_SECRET length 0"},
		{"secret only", []string{"EBAY_CLIENT_SECRET=" + sentinel}, "EBAY_CLIENT_ID length 0, EBAY_CLIENT_SECRET length 26"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("make", "-o", "build", "test-real")
			cmd.Env = append(slices.Clone(base), tc.extra...)
			out, err := cmd.CombinedOutput()
			got := string(out)
			if err == nil {
				t.Errorf("make test-real exits 0 without a full key; output:\n%s", got)
			}
			if !strings.Contains(got, "real proof not run: ") || !strings.Contains(got, tc.want) {
				t.Errorf("expected message %q missing; output:\n%s", tc.want, got)
			}
			if strings.Contains(got, "TestRealSearchAndGet") {
				t.Errorf("the real proof starts before the guard; output:\n%s", got)
			}
			if strings.Contains(got, sentinel) {
				t.Errorf("a variable value is shown; output:\n%s", got)
			}
		})
	}
}
