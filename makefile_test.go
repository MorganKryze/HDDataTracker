// Package hddatatracker n'a que ce test : il tient les cibles du Makefile que le portail ne lance
// pas lui-même. check-templates doit vérifier les deux modèles ; test-real doit s'arrêter sans clé
// et ne jamais montrer de valeur. Sans lui, une recette altérée passerait le portail en vert.
package hddatatracker

import (
	"os"
	"os/exec"
	"path/filepath"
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

// TestEbayDemoChecksTheDemoBuildAgainstTheFakeServer tient la recette de make ebay-demo : le
// connecteur au tag ebaydemo, vérifié par la CLI derrière le faux eBay. La recette ne pose aucun
// identifiant : le build de démonstration a les siens, fixes.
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
		t.Errorf("recette de ebay-demo :\n%s\nattendu :\n%s", strings.Join(cmds, "\n"), strings.Join(want, "\n"))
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

// TestRealProofStopsWithoutKeyAndHidesValues lance la garde de make test-real avec une variable au
// moins vide. Le Makefile n'en reçoit jamais la vraie clé : les EBAY_* de l'environnement sont
// retirées, une valeur témoin les remplace. -o build saute la compilation : seule la garde compte.
func TestRealProofStopsWithoutKeyAndHidesValues(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Fatalf("make introuvable : la garde de test-real n'est pas vérifiable : %v", err)
	}
	const sentinel = "valeur-temoin-jamais-affichee"
	base := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return strings.HasPrefix(name, "EBAY_") || slices.Contains([]string{"MAKEFLAGS", "MFLAGS", "MAKELEVEL"}, name)
	})
	for _, tc := range []struct {
		name  string
		extra []string
		want  string
	}{
		{"aucune variable", nil, "EBAY_CLIENT_ID longueur 0, EBAY_CLIENT_SECRET longueur 0"},
		{"identifiant seul", []string{"EBAY_CLIENT_ID=" + sentinel}, "EBAY_CLIENT_ID longueur 29, EBAY_CLIENT_SECRET longueur 0"},
		{"secret seul", []string{"EBAY_CLIENT_SECRET=" + sentinel}, "EBAY_CLIENT_ID longueur 0, EBAY_CLIENT_SECRET longueur 29"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("make", "-o", "build", "test-real")
			cmd.Env = append(slices.Clone(base), tc.extra...)
			out, err := cmd.CombinedOutput()
			got := string(out)
			if err == nil {
				t.Errorf("make test-real sort avec 0 sans clé complète ; sortie :\n%s", got)
			}
			if !strings.Contains(got, "épreuve réelle non lancée") || !strings.Contains(got, tc.want) {
				t.Errorf("message attendu %q absent ; sortie :\n%s", tc.want, got)
			}
			if strings.Contains(got, "TestRealSearchAndGet") {
				t.Errorf("l'épreuve réelle part avant la garde ; sortie :\n%s", got)
			}
			if strings.Contains(got, sentinel) {
				t.Errorf("la valeur d'une variable s'affiche ; sortie :\n%s", got)
			}
		})
	}
}
