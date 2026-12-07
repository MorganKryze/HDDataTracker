// Commande release-notes : affiche la section d'une version du CHANGELOG, qui devient les notes de
// la GitHub Release du tag.
//
//	go run ./scripts/release-notes <version> [chemin du CHANGELOG]
//
// Sort avec le code 1 si la version n'est pas de la forme X.Y.Z (suffixe de pré-version admis) ou si
// le CHANGELOG n'a pas de section non vide pour elle.
package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// semver est la forme d'une version publiée, sans le « v » du tag ni métadonnée de build.
var semver = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$`)

// linkDef est une définition de lien Markdown en pied de fichier : `[0.1.0]: https://...`.
var linkDef = regexp.MustCompile(`^\[[^\]]+\]:\s`)

// section renvoie le texte sous `## [<version>]`, sans son titre, jusqu'à la section suivante ou aux
// définitions de liens. Une pré-version (0.2.0-rc.1) lit la section de sa version de base :
// [Unreleased] n'est jamais les notes d'une release.
func section(changelog, version string) (string, error) {
	if !semver.MatchString(version) {
		return "", fmt.Errorf("version %q illisible : attendu X.Y.Z, sans le v du tag", version)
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
		return "", fmt.Errorf("aucune section ## [%s] dans le CHANGELOG", base)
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
		return "", fmt.Errorf("la section ## [%s] du CHANGELOG est vide", base)
	}
	return notes, nil
}

func run(args []string) (string, error) {
	if len(args) < 1 || len(args) > 2 {
		return "", errors.New("utilisation : release-notes <version> [chemin du CHANGELOG]")
	}
	path := "CHANGELOG.md"
	if len(args) == 2 {
		path = args[1]
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("lecture de %s : %w", path, err)
	}
	return section(string(raw), args[0])
}

func main() {
	notes, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "release-notes : %v\n", err)
		os.Exit(1)
	}
	fmt.Println(notes)
}
