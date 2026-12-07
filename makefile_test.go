// Package hddatatracker n'a que ce test : il tient la cible check-templates du Makefile, que la CI
// lance, aux deux modèles. Sans lui, une recette amputée d'un modèle passerait le portail en vert.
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
