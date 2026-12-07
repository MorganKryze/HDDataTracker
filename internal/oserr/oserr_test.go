package oserr

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestFrenchNamesTheCauseAndKeepsIt(t *testing.T) {
	dir := t.TempDir()
	_, missing := os.ReadFile(filepath.Join(dir, "absent.json"))
	_, isDir := os.ReadFile(dir)
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"fichier absent", missing, "fichier introuvable"},
		{"accès refusé", &fs.PathError{Op: "open", Path: "/x", Err: syscall.EACCES}, "accès refusé"},
		{"format d'exécutable", &fs.PathError{Op: "fork/exec", Path: "/x", Err: syscall.ENOEXEC}, "format d'exécutable inconnu"},
		{"dossier", isDir, "c'est un dossier"},
		{"chemin à travers un fichier", &fs.PathError{Op: "open", Path: "/x/y", Err: syscall.ENOTDIR}, "un élément du chemin n'est pas un dossier"},
		{"autre errno", &fs.PathError{Op: "write", Path: "/x", Err: syscall.EPIPE}, "erreur système 32"},
		{"autre erreur", errors.New("boom"), "erreur système"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.err == nil {
				t.Fatal("aucune erreur à traduire")
			}
			got := French(c.err)
			if got.Error() != c.want {
				t.Errorf("raison %q, attendu %q", got.Error(), c.want)
			}
			for _, english := range []string{"no such file", "permission denied", "exec format error", "is a directory", "not a directory", "broken pipe", "boom", "open ", "fork/exec"} {
				if strings.Contains(got.Error(), english) {
					t.Errorf("raison en anglais (%q) : %q", english, got.Error())
				}
			}
			if !errors.Is(got, c.err) {
				t.Errorf("la cause %v est perdue", c.err)
			}
		})
	}
	if French(nil) != nil {
		t.Error("nil traduit en erreur")
	}
}
