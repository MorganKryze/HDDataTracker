//go:build real

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// TestRealSearchAndGet queries the real eBay API with the key from the environment: a search,
// then a read of the first listing. Run by make test-real, never in CI.
func TestRealSearchAndGet(t *testing.T) {
	for _, name := range []string{envClientID, envClientSecret} {
		// Only the length is shown: the value must never end up in a log.
		if v := os.Getenv(name); v == "" {
			t.Fatalf("%s missing or empty (length %d)", name, len(v))
		}
	}
	criteria, err := os.ReadFile(filepath.Join("testdata", "real-criteria.json"))
	if err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := run(context.Background(), []string{"search"}, bytes.NewReader(criteria), &out, &errOut, defaultConfig())
	t.Logf("search stderr: %s", errOut.String())
	if code != contract.ExitOK {
		t.Fatalf("search: code %d", code)
	}
	listings := checkSearchOutput(t, out.String())

	id := listings[0].ID
	req, err := json.Marshal(contract.GetRequest{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = run(context.Background(), []string{"get"}, bytes.NewReader(req), &out, &errOut, defaultConfig())
	t.Logf("get stderr: %s", errOut.String())
	if code != contract.ExitOK {
		t.Fatalf("get %q: code %d", id, code)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("get %q: %d lines, expected 1", id, len(lines))
	}
	l, err := contract.DecodeListing([]byte(lines[0]))
	if err != nil {
		t.Fatalf("get %q: line refused by the contract: %v", id, err)
	}
	if l.ID != id {
		t.Fatalf("get %q: id %q returned", id, l.ID)
	}
	t.Log(formatRow(l))
}
