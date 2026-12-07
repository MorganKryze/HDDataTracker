// Package connector vérifie qu'un connecteur respecte le contrat de bout en bout : describe, une
// recherche, la lecture par id et le signalement d'une annonce introuvable.
package connector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/MorganKryze/HDDataTracker/contract"
	"github.com/MorganKryze/HDDataTracker/internal/runner"
)

// absentID est un id qu'aucune boutique ne devrait connaître : get doit répondre par le code 3.
const absentID = "hddatatracker-check-absent"

// maxCited borne les lignes écartées citées dans le rapport ; les autres sont seulement comptées.
const maxCited = 5

// Step est une étape de la vérification.
type Step struct {
	Name   string
	OK     bool
	Detail string
}

// Report rassemble les étapes passées, jusqu'à la première ratée comprise.
type Report struct {
	Steps []Step
}

// OK dit si le connecteur est conforme : au moins une étape, et toutes passent.
func (r Report) OK() bool {
	for _, s := range r.Steps {
		if !s.OK {
			return false
		}
	}
	return len(r.Steps) > 0
}

// Write écrit le rapport en français, une ligne par étape puis le verdict. Le texte venu du
// connecteur y est déjà échappé : la sortie visée est un terminal, jamais du HTML.
func (r Report) Write(w io.Writer) error {
	for _, s := range r.Steps {
		mark := "OK"
		if !s.OK {
			mark = "ÉCHEC"
		}
		if _, err := fmt.Fprintf(w, "%-15s %-6s %s\n", s.Name, mark, s.Detail); err != nil {
			return err
		}
	}
	verdict := "conforme"
	if !r.OK() {
		verdict = "non conforme"
	}
	_, err := fmt.Fprintf(w, "Verdict : %s au contrat %s\n", verdict, contract.Version)
	return err
}

func (r *Report) add(name string, ok bool, detail string) bool {
	r.Steps = append(r.Steps, Step{Name: name, OK: ok, Detail: detail})
	return ok
}

// Check lance le connecteur avec les bornes du lanceur et s'arrête à la première étape ratée.
func Check(ctx context.Context, path string, crit contract.Criteria) Report {
	var r Report
	// Un chemin relatif sans barre oblique serait cherché dans PATH : un autre programme tournerait.
	if !filepath.IsAbs(path) {
		r.add("describe", false, fmt.Sprintf("chemin %q non absolu", path))
		return r
	}
	d, err := runner.Describe(ctx, path, runner.DescribeLimits)
	if err != nil {
		r.add("describe", false, err.Error())
		return r
	}
	r.add("describe", true, describeDetail(d))

	c := runner.Connector{Path: path}
	for _, e := range d.Env {
		c.Env = append(c.Env, e.Name)
	}
	res, err := runner.Search(ctx, c, crit, runner.SearchLimits)
	switch {
	case err != nil:
		r.add("search", false, err.Error()+rejected(res.Rejected))
		return r
	case len(res.Rejected) > 0:
		r.add("search", false, fmt.Sprintf("annonces valides\u202f: %d, lignes écartées\u202f: %d%s", len(res.Listings), len(res.Rejected), rejected(res.Rejected)))
		return r
	case len(res.Listings) == 0:
		r.add("search", false, "aucune annonce rendue, la lecture par id ne peut pas être vérifiée\u202f: élargir les critères avec --criteria")
		return r
	}
	r.add("search", true, fmt.Sprintf("annonces valides\u202f: %d", len(res.Listings)))

	id := res.Listings[0].ID
	if _, err := runner.Get(ctx, c, id, runner.GetLimits); err != nil {
		r.add("get", false, fmt.Sprintf("lecture de %q : %v", id, err))
		return r
	}
	r.add("get", true, fmt.Sprintf("lecture de %q", id))

	_, err = runner.Get(ctx, c, absentID, runner.GetLimits)
	switch {
	case errors.Is(err, runner.ErrNotFound):
		r.add("get id inconnu", true, "code 3 reçu")
	case err == nil:
		r.add("get id inconnu", false, fmt.Sprintf("attendu le code 3, une annonce %q rendue", absentID))
	default:
		r.add("get id inconnu", false, fmt.Sprintf("attendu le code 3, %v", err))
	}
	return r
}

// describeDetail nomme chaque variable déclarée et dit si elle sera transmise, jamais sa valeur ni
// sa longueur : celui qui vérifie un connecteur voit quelle clé de son environnement part chez lui.
func describeDetail(d contract.Description) string {
	vars := "sans clé"
	if len(d.Env) > 0 {
		parts := make([]string, len(d.Env))
		for i, e := range d.Env {
			state, need := "absente", "facultative"
			if _, ok := os.LookupEnv(e.Name); ok {
				state = "présente"
			}
			if e.Required {
				need = "requise"
			}
			parts[i] = fmt.Sprintf("%s %s (%s)", e.Name, state, need)
		}
		vars = "variables\u202f: " + strings.Join(parts, ", ")
	}
	return fmt.Sprintf("%s %s, boutique %q, contrat %s, %s", d.Name, d.Version, d.Shop, d.Contract, vars)
}

// rejected cite les premières lignes écartées, une par ligne de rapport, sous le détail.
func rejected(rs []runner.Rejection) string {
	var b strings.Builder
	for i, rj := range rs {
		if i == maxCited {
			fmt.Fprintf(&b, "\n%23s... et %d autres", "", len(rs)-maxCited)
			break
		}
		fmt.Fprintf(&b, "\n%23sligne %d : %s", "", rj.Line, rj.Reason)
	}
	return b.String()
}
