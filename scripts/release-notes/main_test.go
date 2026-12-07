package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const changelog = `# Changelog

## [Unreleased]

### Added

- Not released yet.

## [0.2.0] - 2026-12-20

Connector contract: 1.1.

### Added

- The eBay connector.

## [0.1.0] - 2026-12-10

### Added

- The connector check command.

## [0.0.9] - 2026-12-01

[Unreleased]: https://github.com/MorganKryze/HDDataTracker/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/MorganKryze/HDDataTracker/compare/v0.1.0...v0.2.0
`

func TestSection(t *testing.T) {
	cases := []struct {
		name, version, want, err string
	}{
		{"middle section", "0.2.0", "Connector contract: 1.1.\n\n### Added\n\n- The eBay connector.", ""},
		{"last section before another", "0.1.0", "### Added\n\n- The connector check command.", ""},
		{"pre-release reads its base version", "0.2.0-rc.1", "Connector contract: 1.1.\n\n### Added\n\n- The eBay connector.", ""},
		{"empty section before the links", "0.0.9", "", "empty"},
		{"missing version", "0.3.0", "", "no section"},
		{"tag v refused", "v0.2.0", "", "unreadable"},
		{"Unreleased refused", "Unreleased", "", "unreadable"},
		{"leading zero refused", "0.02.0", "", "unreadable"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := section(changelog, c.version)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("error %v, want %q", err, c.err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("section = %q, %v\nwant %q", got, err, c.want)
			}
		})
	}
}

func TestSectionCRLF(t *testing.T) {
	got, err := section(strings.ReplaceAll(changelog, "\n", "\r\n"), "0.1.0")
	if err != nil || got != "### Added\n\n- The connector check command." {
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
	if _, err := run(nil); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("without argument: %v", err)
	}
	if _, err := run([]string{"0.1.0", filepath.Join(t.TempDir(), "absent.md")}); err == nil {
		t.Fatal("a missing CHANGELOG must be an error")
	}
}

// TestRepositoryChangelog keeps the repository's CHANGELOG readable by the tool: an [Unreleased]
// section present, and no empty version section.
func TestRepositoryChangelog(t *testing.T) {
	raw, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "\n## [Unreleased]\n") {
		t.Error("the CHANGELOG no longer has a ## [Unreleased] section")
	}
	for line := range strings.SplitSeq(text, "\n") {
		v, ok := strings.CutPrefix(line, "## [")
		if !ok || strings.HasPrefix(v, "Unreleased]") {
			continue
		}
		v, _, _ = strings.Cut(v, "]")
		if _, err := section(text, v); err != nil {
			t.Errorf("version %s: %v", v, err)
		}
	}
}
