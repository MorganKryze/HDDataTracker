// Command release-notes prints the CHANGELOG section of a version, which becomes the notes of the
// tag's GitHub Release.
//
//	go run ./scripts/release-notes <version> [CHANGELOG path]
//
// It exits with code 1 if the version is not of the form X.Y.Z (a pre-release suffix is allowed) or
// if the CHANGELOG has no non empty section for it.
package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// semver is the form of a released version, without the tag's "v" or build metadata.
var semver = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$`)

// linkDef is a Markdown link definition at the foot of the file: `[0.1.0]: https://...`.
var linkDef = regexp.MustCompile(`^\[[^\]]+\]:\s`)

// section returns the text under `## [<version>]`, without its heading, up to the next section or
// the link definitions. A pre-release (0.2.0-rc.1) reads the section of its base version:
// [Unreleased] is never the notes of a release.
func section(changelog, version string) (string, error) {
	if !semver.MatchString(version) {
		return "", fmt.Errorf("version %q is unreadable: expected X.Y.Z, without the tag's v", version)
	}
	base, _, _ := strings.Cut(version, "-")
	lines := strings.Split(strings.ReplaceAll(changelog, "\r\n", "\n"), "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "## ["+base+"]") {
			start = i + 1
			break
		}
	}
	if start == -1 {
		return "", fmt.Errorf("no section ## [%s] in the CHANGELOG", base)
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") || linkDef.MatchString(lines[i]) {
			end = i
			break
		}
	}
	notes := strings.TrimSpace(strings.Join(lines[start:end], "\n"))
	if notes == "" {
		return "", fmt.Errorf("the CHANGELOG section ## [%s] is empty", base)
	}
	return notes, nil
}

func run(args []string) (string, error) {
	if len(args) < 1 || len(args) > 2 {
		return "", errors.New("usage: release-notes <version> [CHANGELOG path]")
	}
	path := "CHANGELOG.md"
	if len(args) == 2 {
		path = args[1]
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", path, err)
	}
	return section(string(raw), args[0])
}

func main() {
	notes, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "release-notes: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(notes)
}
