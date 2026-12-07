package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const changelog = `# Changelog

## [Unreleased]

### Ajouté

- Pas encore publié.

## [0.2.0] - 2026-12-20

Contrat des connecteurs : 1.1.

### Ajouté

- Le connecteur eBay.

## [0.1.0] - 2026-12-10

### Ajouté

- La commande connector check.

## [0.0.9] - 2026-12-01

[Unreleased]: https://github.com/MorganKryze/HDDataTracker/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/MorganKryze/HDDataTracker/compare/v0.1.0...v0.2.0
`

func TestSection(t *testing.T) {
	cases := []struct {
		name, version, want, err string
	}{
		{"section du milieu", "0.2.0", "Contrat des connecteurs : 1.1.\n\n### Ajouté\n\n- Le connecteur eBay.", ""},
		{"dernière section avant une autre", "0.1.0", "### Ajouté\n\n- La commande connector check.", ""},
		{"pré-version lit sa version de base", "0.2.0-rc.1", "Contrat des connecteurs : 1.1.\n\n### Ajouté\n\n- Le connecteur eBay.", ""},
		{"section vide avant les liens", "0.0.9", "", "vide"},
		{"version absente", "0.3.0", "", "aucune section"},
		{"v du tag refusé", "v0.2.0", "", "illisible"},
		{"Unreleased refusé", "Unreleased", "", "illisible"},
		{"zéro en tête refusé", "0.02.0", "", "illisible"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := section(changelog, c.version)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("erreur %v, attendu %q", err, c.err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("section = %q, %v\nattendu %q", got, err, c.want)
			}
		})
	}
}

func TestSectionCRLF(t *testing.T) {
	got, err := section(strings.ReplaceAll(changelog, "\n", "\r\n"), "0.1.0")
	if err != nil || got != "### Ajouté\n\n- La commande connector check." {
		t.Fatalf("section = %q, %v", got, err)
	}
}

func TestRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "CHANGELOG.md")
	if err := os.WriteFile(path, []byte(changelog), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := run([]string{"0.1.0", path}); err != nil || !strings.Contains(got, "connector check") {
		t.Fatalf("run = %q, %v", got, err)
	}
	if _, err := run(nil); err == nil || !strings.Contains(err.Error(), "utilisation") {
		t.Fatalf("sans argument : %v", err)
	}
	if _, err := run([]string{"0.1.0", filepath.Join(t.TempDir(), "absent.md")}); err == nil {
		t.Fatal("un CHANGELOG absent doit être une erreur")
	}
}

// TestRepositoryChangelog garde le CHANGELOG du dépôt lisible par l'outil : une section
// [Unreleased] présente, et aucune section de version vide.
func TestRepositoryChangelog(t *testing.T) {
	raw, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "\n## [Unreleased]\n") {
		t.Error("le CHANGELOG n'a plus de section ## [Unreleased]")
	}
	for line := range strings.SplitSeq(text, "\n") {
		v, ok := strings.CutPrefix(line, "## [")
		if !ok || strings.HasPrefix(v, "Unreleased]") {
			continue
		}
		v, _, _ = strings.Cut(v, "]")
		if _, err := section(text, v); err != nil {
			t.Errorf("version %s : %v", v, err)
		}
	}
}
