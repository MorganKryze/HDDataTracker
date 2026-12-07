// Package templatepython has only this test: it runs the Python template's tests through
// `go test ./...`, so that the gate keeps the template conforming to the contract.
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
		// In CI, a skip would leave the Python template unchecked behind a green check.
		if os.Getenv("CI") != "" {
			t.Fatal("python3 missing from PATH in CI: the Python template tests must run")
		}
		t.Skip("python3 missing from PATH: Python template tests not run")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	// -B and PYTHONDONTWRITEBYTECODE: no __pycache__ left in the template folder.
	cmd := exec.CommandContext(ctx, python, "-B", "-m", "unittest", "-v")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python3 -m unittest failed (%v):\n%s", err, out)
	}
}
