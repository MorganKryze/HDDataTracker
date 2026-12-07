// Commande ebay est le connecteur eBay France : il cherche les annonces par l'API officielle
// Browse sur EBAY_FR et les écrit au format du contrat v1.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/MorganKryze/HDDataTracker/contract"
)

const (
	name    = "ebay"
	version = "0.1.0"
	shop    = "eBay France"
)

const (
	envClientID     = "EBAY_CLIENT_ID"
	envClientSecret = "EBAY_CLIENT_SECRET"
)

const (
	marketplace = "EBAY_FR"
	// pageSize est la plus grande page de la recherche Browse.
	pageSize     = 200
	defaultLimit = 200
)

const (
	// maxInput borne ce qui est lu sur stdin : des critères tiennent en quelques centaines d'octets.
	maxInput = 1 << 20
	// maxBody borne chaque réponse eBay lue : une page de 200 articles en fait quelques centaines
	// de Kio.
	maxBody = 4 << 20
)

var (
	errBadInput      = errors.New("demande refusée")
	errNotConfigured = errors.New("connecteur non configuré")
	errRateLimited   = errors.New("eBay limite les appels (429), réessayer plus tard")
	errNotFound      = errors.New("annonce introuvable")
)

// maxSkipLines borne les lignes d'annonces écartées sur stderr ; le total par raison suit.
const maxSkipLines = 20

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr, defaultConfig()))
}

// run exécute l'opération args[0] et rend le code de sortie du contrat. Les erreurs vont sur
// stderr, en français, sans jamais la valeur d'une variable d'environnement ni le jeton.
func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, cfg config) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, "usage\u202f: %s describe|search\n", name)
		return contract.ExitBadInput
	}
	var err error
	switch args[0] {
	case "describe":
		err = describe(stdout)
	case "search":
		if cfg, err = buildEndpoints(cfg); err == nil {
			err = search(ctx, stdin, stdout, stderr, cfg)
		}
	case "get":
		if cfg, err = buildEndpoints(cfg); err == nil {
			err = get(ctx, stdin, stdout, cfg)
		}
	default:
		err = fmt.Errorf("%w\u202f: opération inconnue «\u202f%s\u202f», attendu describe ou search", errBadInput, args[0])
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s\u202f: %v\n", name, err)
	}
	return exitCode(err)
}

// exitCode traduit une erreur en code de sortie du contrat.
func exitCode(err error) int {
	switch {
	case err == nil:
		return contract.ExitOK
	case errors.Is(err, errBadInput):
		return contract.ExitBadInput
	case errors.Is(err, errNotFound):
		return contract.ExitNotFound
	case errors.Is(err, errRateLimited):
		return contract.ExitRateLimited
	case errors.Is(err, errNotConfigured):
		return contract.ExitNotConfigured
	}
	return contract.ExitError
}

// describe ne lit aucune variable : le cœur l'appelle avant toute configuration.
func describe(stdout io.Writer) error {
	return newEncoder(stdout).Encode(contract.Description{
		Contract: contract.Version,
		Name:     name,
		Version:  version,
		Shop:     shop,
		Criteria: []string{"query", "conditions", "max_price", "ship_to", "limit"},
		Env: append([]contract.EnvVar{
			{Name: envClientID, Required: true},
			{Name: envClientSecret, Required: true},
		}, buildEnv...),
		// Quota Browse par défaut d'un compte eBay.
		Limits: contract.Limits{RequestsPerDay: 5000, MaxResults: contract.MaxLimit},
	})
}

// searchPage est une page de la recherche Browse.
type searchPage struct {
	Next          string     `json:"next"`
	ItemSummaries []ebayItem `json:"itemSummaries"`
}

func search(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, cfg config) error {
	var c contract.Criteria
	if err := readJSON(stdin, &c); err != nil {
		return err
	}
	if err := c.Validate(); err != nil {
		return fmt.Errorf("%w\u202f: %v", errBadInput, err)
	}
	q, err := searchParams(c)
	if err != nil {
		return err
	}
	limit := c.Limit
	if limit == 0 {
		limit = defaultLimit
	}

	ctx, cancel := context.WithTimeout(ctx, cfg.searchTimeout)
	defer cancel()
	s, err := newSession(ctx, cfg)
	if err != nil {
		return err
	}

	enc := newEncoder(stdout)
	skipped := newSkipLog(stderr)
	defer skipped.total()
	written := map[string]bool{}
	// Une page de plus que nécessaire compense les articles écartés, sans faire courir les appels.
	maxPages := (limit+pageSize-1)/pageSize + 1
	for page := 0; page < maxPages && len(written) < limit; page++ {
		q.Set("offset", strconv.Itoa(page*pageSize))
		var p searchPage
		if err := s.getJSON(ctx, "/item_summary/search", q, shipTo(c), &p); err != nil {
			return fmt.Errorf("recherche eBay\u202f: %w", err)
		}
		for _, it := range p.ItemSummaries {
			if len(written) == limit {
				break
			}
			l, err := toListing(it)
			if err != nil {
				skipped.add(it.ItemID, err)
				continue
			}
			if written[l.ID] {
				skipped.add(l.ID, &skipError{reason: "doublon", err: errors.New("id déjà écrit")})
				continue
			}
			if err := enc.Encode(l); err != nil {
				return fmt.Errorf("écriture sur stdout\u202f: %w", err)
			}
			written[l.ID] = true
		}
		if p.Next == "" || len(p.ItemSummaries) == 0 {
			break
		}
	}
	return nil
}

// skipLog écrit sur stderr les premiers articles écartés, puis un total par raison.
type skipLog struct {
	w      io.Writer
	lines  int
	counts map[string]int
}

func newSkipLog(w io.Writer) *skipLog { return &skipLog{w: w, counts: map[string]int{}} }

func (s *skipLog) add(id string, err error) {
	reason := "texte"
	var se *skipError
	if errors.As(err, &se) {
		reason = se.reason
	}
	s.counts[reason]++
	if s.lines < maxSkipLines {
		s.lines++
		fmt.Fprintf(s.w, "%s\u202f: annonce %q écartée (%s)\u202f: %v\n", name, id, reason, err)
	}
}

func (s *skipLog) total() {
	var parts []string
	for _, r := range skipReasons {
		if n := s.counts[r]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", r, n))
		}
	}
	if len(parts) > 0 {
		fmt.Fprintf(s.w, "%s\u202f: annonces écartées\u202f: %s\n", name, strings.Join(parts, ", "))
	}
}

// readJSON lit un seul objet JSON sur stdin. Les clés inconnues sont ignorées, comme le veut le
// contrat ; une entrée illisible est une demande refusée.
func readJSON(stdin io.Reader, v any) error {
	raw, err := io.ReadAll(io.LimitReader(stdin, maxInput+1))
	if err != nil {
		return fmt.Errorf("lecture de stdin\u202f: %w", err)
	}
	if len(raw) > maxInput {
		return fmt.Errorf("%w\u202f: entrée de plus de %d octets", errBadInput, maxInput)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%w\u202f: JSON illisible sur stdin (%v)", errBadInput, err)
	}
	return nil
}

// newEncoder écrit une valeur par ligne, sans échapper < > & : les titres restent lisibles et le
// cœur échappe à l'affichage.
func newEncoder(w io.Writer) *json.Encoder {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc
}
