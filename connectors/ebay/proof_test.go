package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// maxLoggedRows caps the listings the proof logs: enough to judge by eye.
const maxLoggedRows = 20

// checkSearchOutput checks a search output as the core does: each line passes the contract, no id
// comes back, at least one listing, prices in euros. It logs the first listings and returns them
// in output order.
func checkSearchOutput(t testing.TB, out string) []contract.Listing {
	t.Helper()
	var listings []contract.Listing
	var ids []string
	sc := bufio.NewScanner(strings.NewReader(out))
	for n := 1; sc.Scan(); n++ {
		l, err := contract.DecodeListing(sc.Bytes())
		if err != nil {
			t.Fatalf("line %d refused by the contract: %v", n, err)
		}
		if slices.Contains(ids, l.ID) {
			t.Fatalf("line %d: id %q already written", n, l.ID)
		}
		if l.Price.Currency != "EUR" {
			t.Fatalf("line %d: price in %s, expected EUR", n, l.Price.Currency)
		}
		ids = append(ids, l.ID)
		listings = append(listings, l)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("reading stdout: %v", err)
	}
	if len(listings) == 0 {
		t.Fatal("no listing written")
	}
	for _, l := range listings[:min(len(listings), maxLoggedRows)] {
		t.Log(formatRow(l))
	}
	return listings
}

// formatRow writes a listing on one readable line: id, price, shipping, condition and title.
func formatRow(l contract.Listing) string {
	shipping := "shipping unknown"
	if l.Shipping != nil {
		shipping = "shipping " + formatMoney(*l.Shipping)
	}
	return fmt.Sprintf("%s  %s  %s  %s  %s", l.ID, formatMoney(l.Price), shipping, l.Condition, l.Title)
}

// formatMoney writes an amount in cents with a decimal point and its currency: 18990 EUR gives
// 189.90 EUR.
func formatMoney(m contract.Money) string {
	return fmt.Sprintf("%d.%02d %s", m.Amount/100, m.Amount%100, m.Currency)
}

func TestProofOnFixtures(t *testing.T) {
	criteria, err := os.ReadFile(filepath.Join("testdata", "real-criteria.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := searchFixture(t)
	code, out, errOut := call(t, f.cfg, "search", string(criteria))
	if code != contract.ExitOK {
		t.Fatalf("search: code %d, stderr %q", code, errOut)
	}
	listings := checkSearchOutput(t, out)
	ids := make([]string, 0, len(listings))
	for _, l := range listings {
		ids = append(ids, l.ID)
	}
	want := []string{
		"v1|110000000001|0", "v1|110000000002|0", "v1|110000000003|0",
		"v1|110000000004|0", "v1|110000000005|0", "v1|110000000010|0",
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("ids %v, expected %v", ids, want)
	}

	row := formatRow(listings[1])
	wantRow := `v1|110000000002|0  149.00 EUR  shipping 9.90 EUR  used  Disque dur NAS 12 To 3,5" SATA exemple 2`
	if row != wantRow {
		t.Errorf("row %q, expected %q", row, wantRow)
	}
	if row := formatRow(listings[2]); !strings.Contains(row, "shipping unknown") {
		t.Errorf("nil shipping: row %q without \"shipping unknown\"", row)
	}
}
