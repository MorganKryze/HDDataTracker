// Command template-go is a sample connector that follows the v1 contract without network or key.
// It is a starting point: copy the folder, replace the hard-coded listings with the call to the
// real shop, keep the rest.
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
	shop    = "Example shop"
)

// maxInput bounds what is read on stdin: criteria fit in a few hundred bytes.
const maxInput = 1 << 20

// errBadInput marks a refused request, which exits with code 2.
var errBadInput = errors.New("request refused")

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run executes the operation args[0] and returns the contract's exit code. Errors go to stderr,
// never with the value of an environment variable.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, "usage: %s describe|search|get\n", name)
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
			fmt.Fprintf(stderr, "%s: listing not found\n", name)
			return contract.ExitNotFound
		}
	default:
		err = fmt.Errorf("%w: unknown operation %q, expected describe, search or get", errBadInput, args[0])
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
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
		// A real shop declares its key here, for example {Name: "MY_SHOP_API_KEY", Required: true}.
		Limits: contract.Limits{MaxResults: contract.MaxLimit},
	})
}

func search(stdin io.Reader, stdout io.Writer) error {
	var c contract.Criteria
	if err := readJSON(stdin, &c); err != nil {
		return err
	}
	if err := c.Validate(); err != nil {
		return fmt.Errorf("%w: %v", errBadInput, err)
	}
	// This is where a real connector calls the shop, passing the criteria it can filter itself, then
	// pages up to c.Limit. The template filters its samples in memory.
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
		return false, fmt.Errorf("%w: field id: empty", errBadInput)
	}
	// This is where a real connector reads the listing by its id. It answers "not found" only if the
	// shop says the listing no longer exists: a network error exits with code 1.
	for _, l := range samples() {
		if l.ID == req.ID {
			return true, writeJSON(stdout, l)
		}
	}
	return false, nil
}

// matches applies the criteria declared in describe.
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
	// The maximum price applies to the price alone, since shipping may be unknown; a listing in
	// another currency is excluded rather than converted.
	if m := c.MaxPrice; m != nil && (l.Price.Currency != m.Currency || l.Price.Amount > m.Amount) {
		return false
	}
	return true
}

// samples returns the sample listings: amounts in cents, one unknown shipping (nil), one used
// drive.
func samples() []contract.Listing {
	free := &contract.Money{Amount: 0, Currency: "EUR"}
	return []contract.Listing{
		{
			ID:           "example-1",
			Title:        "Seagate IronWolf 8TB NAS hard drive 3.5″ SATA",
			URL:          "https://shop.example/listings/example-1",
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
			ID:           "example-2",
			Title:        "WD Red Plus 12TB NAS hard drive 3.5″ SATA",
			URL:          "https://shop.example/listings/example-2",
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
			ID:            "example-3",
			Title:         "Toshiba N300 16TB NAS hard drive 3.5″ SATA, refurbished",
			URL:           "https://shop.example/listings/example-3",
			Price:         contract.Money{Amount: 31990, Currency: "EUR"},
			Shipping:      &contract.Money{Amount: 990, Currency: "EUR"},
			Condition:     contract.ConditionRefurbished,
			ConditionText: "Refurbished by the manufacturer, 2 year warranty",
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

// readJSON reads a single JSON object on stdin. Unknown keys are ignored, as the contract
// requires; an unreadable input is a refused request.
func readJSON(stdin io.Reader, v any) error {
	raw, err := io.ReadAll(io.LimitReader(stdin, maxInput+1))
	if err != nil {
		return fmt.Errorf("reading stdin: %w", err)
	}
	if len(raw) > maxInput {
		return fmt.Errorf("%w: input of more than %d bytes", errBadInput, maxInput)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%w: unreadable JSON on stdin (%v)", errBadInput, err)
	}
	return nil
}

// writeJSON writes v on a single line: Encode adds the newline that separates the listings.
func writeJSON(stdout io.Writer, v any) error {
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("writing to stdout: %w", err)
	}
	return nil
}
