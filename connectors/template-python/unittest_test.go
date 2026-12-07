// Package templatepython n'a que ce test : il fait passer les tests du modèle Python par
// `go test ./...`, pour que le portail garde le modèle conforme au contrat.
package templatepython

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestPythonTemplateUnittests(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		// En CI, un saut laisserait le modèle Python sans vérification derrière un check vert.
		if os.Getenv("CI") != "" {
			t.Fatal("python3 absent du PATH en CI : les tests du modèle Python doivent tourner")
		}
		t.Skip("python3 absent du PATH : tests du modèle Python non lancés")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	// -B et PYTHONDONTWRITEBYTECODE : aucun __pycache__ laissé dans le dossier du modèle.
	cmd := exec.CommandContext(ctx, python, "-B", "-m", "unittest", "-v")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python3 -m unittest en échec (%v) :\n%s", err, out)
	}
}
