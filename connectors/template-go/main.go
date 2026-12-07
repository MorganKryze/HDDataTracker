// Commande template-go est un connecteur d'exemple qui respecte le contrat v1 sans réseau ni clé.
// Il sert de point de départ : copier le dossier, remplacer les annonces en dur par l'appel à la
// vraie boutique, garder le reste.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/MorganKryze/HDDataTracker/contract"
)

const (
	name    = "template-go"
	version = "0.1.0"
	shop    = "Boutique d'exemple"
)

// maxInput borne ce qui est lu sur stdin : des critères tiennent en quelques centaines d'octets.
const maxInput = 1 << 20

// errBadInput marque une demande refusée, qui sort avec le code 2.
var errBadInput = errors.New("demande refusée")

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run exécute l'opération args[0] et rend le code de sortie du contrat. Les erreurs vont sur
// stderr, en français, sans jamais la valeur d'une variable d'environnement.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, "usage : %s describe|search|get\n", name)
		return contract.ExitBadInput
	}
	var err error
	switch args[0] {
	case "describe":
		err = describe(stdout)
	case "search":
		err = search(stdin, stdout)
	case "get":
		var found bool
		found, err = get(stdin, stdout)
		if err == nil && !found {
			fmt.Fprintf(stderr, "%s : annonce introuvable\n", name)
			return contract.ExitNotFound
		}
	default:
		err = fmt.Errorf("%w : opération inconnue « %s », attendu describe, search ou get", errBadInput, args[0])
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s : %v\n", name, err)
		if errors.Is(err, errBadInput) {
			return contract.ExitBadInput
		}
		return contract.ExitError
	}
	return contract.ExitOK
}

func describe(stdout io.Writer) error {
	return writeJSON(stdout, contract.Description{
		Contract: contract.Version,
		Name:     name,
		Version:  version,
		Shop:     shop,
		Criteria: []string{"query", "capacity_gb_min", "capacity_gb_max", "conditions", "max_price", "limit"},
		// Une vraie boutique déclare ici sa clé, par exemple {Name: "MA_BOUTIQUE_API_KEY", Required: true}.
		Limits: contract.Limits{MaxResults: contract.MaxLimit},
	})
}

func search(stdin io.Reader, stdout io.Writer) error {
	var c contract.Criteria
	if err := readJSON(stdin, &c); err != nil {
		return err
	}
	if err := c.Validate(); err != nil {
		return fmt.Errorf("%w : %v", errBadInput, err)
	}
	// C'est ici qu'un vrai connecteur appelle la boutique, en lui passant les critères qu'elle sait
	// filtrer elle-même, puis pagine jusqu'à c.Limit. Le modèle filtre ses exemples en mémoire.
	n := 0
	for _, l := range samples() {
		if c.Limit > 0 && n == c.Limit {
			break
		}
		if !matches(l, c) {
			continue
		}
		if err := writeJSON(stdout, l); err != nil {
			return err
		}
		n++
	}
	return nil
}

func get(stdin io.Reader, stdout io.Writer) (bool, error) {
	var req contract.GetRequest
	if err := readJSON(stdin, &req); err != nil {
		return false, err
	}
	if req.ID == "" {
		return false, fmt.Errorf("%w : champ id vide", errBadInput)
	}
	// C'est ici qu'un vrai connecteur lit l'annonce par son id. Il ne rend « introuvable » que si
	// la boutique dit que l'annonce n'existe plus : une erreur réseau sort avec le code 1.
	for _, l := range samples() {
		if l.ID == req.ID {
			return true, writeJSON(stdout, l)
		}
	}
	return false, nil
}

// matches applique les critères déclarés dans describe.
func matches(l contract.Listing, c contract.Criteria) bool {
	title := strings.ToLower(l.Title)
	for _, word := range strings.Fields(strings.ToLower(c.Query)) {
		if !strings.Contains(title, word) {
			return false
		}
	}
	if c.CapacityGBMin > 0 && l.CapacityGB < c.CapacityGBMin {
		return false
	}
	if c.CapacityGBMax > 0 && l.CapacityGB > c.CapacityGBMax {
		return false
	}
	if len(c.Conditions) > 0 && !slices.Contains(c.Conditions, l.Condition) {
		return false
	}
	// Le prix maximum porte sur le prix seul, la livraison pouvant être inconnue ; une annonce dans
	// une autre devise est écartée plutôt que convertie.
	if m := c.MaxPrice; m != nil && (l.Price.Currency != m.Currency || l.Price.Amount > m.Amount) {
		return false
	}
	return true
}

// samples rend les annonces d'exemple : montants en centimes, une livraison inconnue (nil), une
// annonce d'occasion.
func samples() []contract.Listing {
	free := &contract.Money{Amount: 0, Currency: "EUR"}
	return []contract.Listing{
		{
			ID:           "exemple-1",
			Title:        "Disque dur NAS Seagate IronWolf 8 To 3,5\" SATA",
			URL:          "https://boutique.example/annonces/exemple-1",
			Price:        contract.Money{Amount: 15900, Currency: "EUR"},
			Shipping:     nil,
			Condition:    contract.ConditionUsed,
			Availability: "in_stock",
			BuyingFormat: "fixed_price",
			CapacityGB:   8000,
			FormFactor:   "3.5",
			Interface:    "sata",
			Brand:        "Seagate",
			Model:        "ST8000VN004",
			ItemCountry:  "FR",
		},
		{
			ID:           "exemple-2",
			Title:        "Disque dur NAS WD Red Plus 12 To 3,5\" SATA",
			URL:          "https://boutique.example/annonces/exemple-2",
			Price:        contract.Money{Amount: 23990, Currency: "EUR"},
			Shipping:     free,
			Condition:    contract.ConditionNew,
			Availability: "in_stock",
			BuyingFormat: "fixed_price",
			CapacityGB:   12000,
			FormFactor:   "3.5",
			Interface:    "sata",
			Brand:        "WD",
			Model:        "WD120EFBX",
			ItemCountry:  "FR",
		},
		{
			ID:            "exemple-3",
			Title:         "Disque dur NAS Toshiba N300 16 To 3,5\" SATA reconditionné",
			URL:           "https://boutique.example/annonces/exemple-3",
			Price:         contract.Money{Amount: 31990, Currency: "EUR"},
			Shipping:      &contract.Money{Amount: 990, Currency: "EUR"},
			Condition:     contract.ConditionRefurbished,
			ConditionText: "Reconditionné par le fabricant, garantie 2 ans",
			Availability:  "limited",
			BuyingFormat:  "fixed_price",
			CapacityGB:    16000,
			FormFactor:    "3.5",
			Interface:     "sata",
			Brand:         "Toshiba",
			Model:         "HDWG160",
			ItemCountry:   "DE",
		},
	}
}

// readJSON lit un seul objet JSON sur stdin. Les clés inconnues sont ignorées, comme le veut le
// contrat ; une entrée illisible est une demande refusée.
func readJSON(stdin io.Reader, v any) error {
	raw, err := io.ReadAll(io.LimitReader(stdin, maxInput+1))
	if err != nil {
		return fmt.Errorf("lecture de stdin : %w", err)
	}
	if len(raw) > maxInput {
		return fmt.Errorf("%w : entrée de plus de %d octets", errBadInput, maxInput)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%w : JSON illisible sur stdin (%v)", errBadInput, err)
	}
	return nil
}

// writeJSON écrit v sur une seule ligne : Encode ajoute le saut de ligne qui sépare les annonces.
func writeJSON(stdout io.Writer, v any) error {
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("écriture sur stdout : %w", err)
	}
	return nil
}
