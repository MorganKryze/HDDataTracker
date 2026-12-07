// Package oserr dit en français pourquoi un appel au système a échoué. Le texte d'os et de
// syscall est en anglais et recopie des chemins internes : il n'atteint jamais l'utilisateur.
package oserr

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"
)

type frenchError struct {
	reason string
	err    error
}

func (e *frenchError) Error() string { return e.reason }

// Unwrap garde la cause : errors.Is(err, fs.ErrNotExist) reste vrai après la traduction.
func (e *frenchError) Unwrap() error { return e.err }

// French rend err avec une raison française, sans le chemin ni l'opération, que l'appelant nomme
// déjà. nil reste nil.
func French(err error) error {
	if err == nil {
		return nil
	}
	return &frenchError{reason: reason(err), err: err}
}

func reason(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "fichier introuvable"
	case errors.Is(err, fs.ErrPermission):
		return "accès refusé"
	case errors.Is(err, syscall.ENOEXEC):
		return "format d'exécutable inconnu"
	case errors.Is(err, syscall.EISDIR):
		return "c'est un dossier"
	case errors.Is(err, syscall.ENOTDIR):
		return "un élément du chemin n'est pas un dossier"
	}
	// Les autres cas sont rares : le numéro suffit à les retrouver (man 2 intro).
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return fmt.Sprintf("erreur système %d", int(errno))
	}
	return "erreur système"
}
