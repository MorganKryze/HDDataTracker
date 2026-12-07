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

// TestRealSearchAndGet interroge la vraie API eBay avec la clé de l'environnement : une
// recherche, puis la lecture de la première annonce. Lancé par make test-real, jamais en CI.
func TestRealSearchAndGet(t *testing.T) {
	for _, name := range []string{envClientID, envClientSecret} {
		// Seule la longueur se montre : la valeur ne doit jamais finir dans un journal.
		if v := os.Getenv(name); v == "" {
			t.Fatalf("%s absente ou vide (longueur %d)", name, len(v))
		}
	}
	criteria, err := os.ReadFile(filepath.Join("testdata", "real-criteria.json"))
	if err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := run(context.Background(), []string{"search"}, bytes.NewReader(criteria), &out, &errOut, defaultConfig())
	t.Logf("stderr de search\u202f: %s", errOut.String())
	if code != contract.ExitOK {
		t.Fatalf("search\u202f: code %d", code)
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
	t.Logf("stderr de get\u202f: %s", errOut.String())
	if code != contract.ExitOK {
		t.Fatalf("get %q\u202f: code %d", id, code)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("get %q\u202f: %d lignes, attendu 1", id, len(lines))
	}
	l, err := contract.DecodeListing([]byte(lines[0]))
	if err != nil {
		t.Fatalf("get %q\u202f: ligne refusée par le contrat\u202f: %v", id, err)
	}
	if l.ID != id {
		t.Fatalf("get %q\u202f: id %q renvoyé", id, l.ID)
	}
	t.Log(formatRow(l))
}
