// Package hddatatracker has only these tests: they hold the Makefile recipes that the CI and the
// release run. Without them, a cut down recipe would pass the gate green.
package hddatatracker

import (
	"os"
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
