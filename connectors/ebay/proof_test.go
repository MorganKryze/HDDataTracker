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

// maxLoggedRows borne les annonces journalisées par l'épreuve : assez pour juger à l'œil.
const maxLoggedRows = 20

// checkSearchOutput vérifie la sortie d'une recherche comme le cœur : chaque ligne passe le
// contrat, aucun id ne revient, au moins une annonce, prix en euros. Elle journalise les
// premières annonces et les rend dans l'ordre de la sortie.
func checkSearchOutput(t testing.TB, out string) []contract.Listing {
	t.Helper()
	var listings []contract.Listing
	var ids []string
	sc := bufio.NewScanner(strings.NewReader(out))
	for n := 1; sc.Scan(); n++ {
		l, err := contract.DecodeListing(sc.Bytes())
		if err != nil {
			t.Fatalf("ligne %d refusée par le contrat\u202f: %v", n, err)
		}
		if slices.Contains(ids, l.ID) {
			t.Fatalf("ligne %d\u202f: id %q déjà écrit", n, l.ID)
		}
		if l.Price.Currency != "EUR" {
			t.Fatalf("ligne %d\u202f: prix en %s, attendu EUR", n, l.Price.Currency)
		}
		ids = append(ids, l.ID)
		listings = append(listings, l)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("lecture de stdout\u202f: %v", err)
	}
	if len(listings) == 0 {
		t.Fatal("aucune annonce écrite")
	}
	for _, l := range listings[:min(len(listings), maxLoggedRows)] {
		t.Log(formatRow(l))
	}
	return listings
}

// formatRow rend une annonce sur une ligne lisible : id, prix, livraison, état et titre.
func formatRow(l contract.Listing) string {
	shipping := "livraison inconnue"
	if l.Shipping != nil {
		shipping = "livraison " + formatMoney(*l.Shipping)
	}
	return fmt.Sprintf("%s  %s  %s  %s  %s", l.ID, formatMoney(l.Price), shipping, l.Condition, l.Title)
}

// formatMoney écrit un montant en centimes avec la virgule décimale : 18990 EUR donne 189,90 €.
func formatMoney(m contract.Money) string {
	unit := m.Currency
	if unit == "EUR" {
		unit = "€"
	}
	return fmt.Sprintf("%d,%02d %s", m.Amount/100, m.Amount%100, unit)
}

func TestProofOnFixtures(t *testing.T) {
	criteria, err := os.ReadFile(filepath.Join("testdata", "real-criteria.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := searchFixture(t)
	code, out, errOut := call(t, f.cfg, "search", string(criteria))
	if code != contract.ExitOK {
		t.Fatalf("search : code %d, stderr %q", code, errOut)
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
		t.Fatalf("ids %v, attendu %v", ids, want)
	}

	row := formatRow(listings[1])
	wantRow := `v1|110000000002|0  149,00 €  livraison 9,90 €  used  Disque dur NAS 12 To 3,5" SATA exemple 2`
	if row != wantRow {
		t.Errorf("ligne %q, attendu %q", row, wantRow)
	}
	if row := formatRow(listings[2]); !strings.Contains(row, "livraison inconnue") {
		t.Errorf("livraison nil : ligne %q sans « livraison inconnue »", row)
	}
}
