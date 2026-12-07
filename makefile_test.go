// Package hddatatracker n'a que ces tests : ils tiennent les recettes du Makefile que lancent la CI
// et la release. Sans eux, une recette amputée passerait le portail en vert.
package hddatatracker

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// recipe renvoie les commandes de la règle target, telles qu'écrites dans le Makefile.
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
		t.Fatalf("règle %s absente du Makefile", target)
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
			t.Errorf("check-templates ne lance plus %q ; recette :\n%s", want, strings.Join(cmds, "\n"))
		}
	}
}

func TestCIRunsCheckTemplates(t *testing.T) {
	data, err := os.ReadFile(".github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "- run: make check-templates\n") {
		t.Error("la CI ne lance plus make check-templates : les modèles ne seraient plus vérifiés par la CLI")
	}
}

// TestDistInjectsVersion tient la recette dist aux quatre plateformes publiées et à l'injection de
// la version : sans -X main.version, chaque binaire publié se dirait « dev ».
func TestDistInjectsVersion(t *testing.T) {
	data, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	makefile := string(data)
	if !strings.Contains(makefile, "PLATFORMS := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64\n") {
		t.Error("PLATFORMS ne liste plus darwin et linux, en amd64 et arm64")
	}
	cmds := strings.Join(recipe(t, makefile, "dist"), "\n")
	for _, want := range []string{"-X main.version=$(VERSION)", "CGO_ENABLED=0", "-trimpath", "shasum -a 256 hddatatracker-* > SHA256SUMS"} {
		if !strings.Contains(cmds, want) {
			t.Errorf("la recette dist ne contient plus %q ; recette :\n%s", want, cmds)
		}
	}
}

// TestReleaseBuildsWithMakeDist garde une seule recette de build : le workflow de release passe par
// make dist et prend ses notes dans le CHANGELOG.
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
			t.Errorf("le workflow de release ne contient plus %q", want)
		}
	}
}
