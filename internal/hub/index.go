// Package hub lit l'index des connecteurs connus, hub/index.json. L'index est une donnée : rien
// n'y est téléchargé ni exécuté.
package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// FormatVersion est la seule version du format de l'index que ce cœur lit.
const FormatVersion = 1

// Entry est un connecteur publié dans le hub.
type Entry struct {
	Name        string `json:"name"`
	Repo        string `json:"repo"`
	Contract    string `json:"contract"`
	Shop        string `json:"shop"`
	Description string `json:"description"`
}

// Index est le contenu de hub/index.json.
type Index struct {
	Version    int     `json:"version"`
	Connectors []Entry `json:"connectors"`
}

// Load lit un index et le valide. Une clé inconnue est refusée : l'index est écrit à la main, une
// faute de frappe doit se voir à la relecture de la pull request plutôt que passer en silence.
func Load(r io.Reader) (Index, error) {
	var idx Index
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&idx); err != nil {
		return Index{}, fmt.Errorf("index du hub : JSON invalide : %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Index{}, errors.New("index du hub : données après l'objet JSON")
	}
	if idx.Version != FormatVersion {
		return Index{}, fmt.Errorf("index du hub : version %d, ce cœur lit la version %d", idx.Version, FormatVersion)
	}
	seen := map[string]bool{}
	for i, e := range idx.Connectors {
		if err := e.validate(); err != nil {
			return Index{}, fmt.Errorf("index du hub, entrée %d (%q) : %w", i+1, e.Name, err)
		}
		if seen[e.Name] {
			return Index{}, fmt.Errorf("index du hub, entrée %d : nom %q en double", i+1, e.Name)
		}
		seen[e.Name] = true
	}
	return idx, nil
}

func (e Entry) validate() error {
	if !contract.ValidName(e.Name) {
		return errors.New("champ name : minuscules, chiffres et tirets, 40 caractères au plus")
	}
	u, err := url.Parse(e.Repo)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("champ repo : adresse https absolue attendue, sans identifiants")
	}
	if err := contract.CompatibleVersion(e.Contract); err != nil {
		return fmt.Errorf("champ contract : %w", err)
	}
	if strings.TrimSpace(e.Shop) == "" {
		return errors.New("champ shop : vide")
	}
	return nil
}
