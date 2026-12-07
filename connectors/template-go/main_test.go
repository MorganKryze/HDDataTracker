package main

import (
	"bufio"
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// call lance une opération du modèle comme le ferait le cœur et rend le code, stdout et stderr.
func call(t *testing.T, op, input string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run([]string{op}, strings.NewReader(input), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// searchListings lance une recherche, vérifie chaque ligne avec le contrat et rend les annonces.
func searchListings(t *testing.T, criteria string) []contract.Listing {
	t.Helper()
	code, out, errOut := call(t, "search", criteria)
	if code != contract.ExitOK {
		t.Fatalf("search %s : code %d, stderr %q", criteria, code, errOut)
	}
	var listings []contract.Listing
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for n := 1; sc.Scan(); n++ {
		l, err := contract.DecodeListing(sc.Bytes())
		if err != nil {
			t.Fatalf("ligne %d refusée par le contrat : %v (%s)", n, err, sc.Text())
		}
		if seen[l.ID] {
			t.Fatalf("ligne %d : id %q déjà reçu", n, l.ID)
		}
		seen[l.ID] = true
		listings = append(listings, l)
	}
	return listings
}

func TestDescribeIsValid(t *testing.T) {
	code, out, errOut := call(t, "describe", "")
	if code != contract.ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	d, err := contract.DecodeDescription([]byte(out))
	if err != nil {
		t.Fatalf("describe refusé par le contrat : %v", err)
	}
	if d.Name != "template-go" {
		t.Errorf("name = %q, attendu template-go", d.Name)
	}
	if d.RequiresKey() {
		t.Errorf("le modèle ne doit exiger aucune variable : %+v", d.Env)
	}
	for _, k := range []string{"query", "capacity_gb_min", "capacity_gb_max", "conditions", "max_price", "limit"} {
		if !strings.Contains(strings.Join(d.Criteria, ","), k) {
			t.Errorf("critère %q non déclaré : %v", k, d.Criteria)
		}
	}
}

func TestSearchLinesAreValidListings(t *testing.T) {
	listings := searchListings(t, `{}`)
	if len(listings) != 3 {
		t.Fatalf("%d annonces, attendu les 3 d'exemple", len(listings))
	}
	var unknownShipping, used bool
	for _, l := range listings {
		unknownShipping = unknownShipping || l.Shipping == nil
		used = used || l.Condition == contract.ConditionUsed
	}
	if !unknownShipping || !used {
		t.Errorf("les exemples doivent montrer une livraison inconnue (%v) et une occasion (%v)", unknownShipping, used)
	}
	// Les critères que `connector check` envoie par défaut doivent trouver des annonces.
	if got := searchListings(t, `{"query":"disque dur NAS","ship_to":"FR","limit":5}`); len(got) == 0 {
		t.Error("la recherche par défaut de la vérification ne renvoie rien")
	}
}

func TestSearchAppliesCriteria(t *testing.T) {
	// Exemples : exemple-1 IronWolf 8 To d'occasion à 159,00 EUR, exemple-2 WD Red 12 To neuf à
	// 239,90 EUR, exemple-3 Toshiba 16 To reconditionné à 319,90 EUR. Les bornes sont incluses.
	cases := []struct {
		criteria string
		want     []string
	}{
		{`{"query":"ironwolf"}`, []string{"exemple-1"}},
		{`{"query":"IronWolf 8"}`, []string{"exemple-1"}},
		// Chaque mot doit figurer dans le titre : un mot présent ne suffit pas.
		{`{"query":"ironwolf toshiba"}`, []string{}},
		{`{"capacity_gb_min":12000}`, []string{"exemple-2", "exemple-3"}},
		{`{"capacity_gb_max":12000}`, []string{"exemple-1", "exemple-2"}},
		{`{"capacity_gb_min":12000,"capacity_gb_max":12000}`, []string{"exemple-2"}},
		{`{"conditions":["used"]}`, []string{"exemple-1"}},
		{`{"conditions":["new","refurbished"]}`, []string{"exemple-2", "exemple-3"}},
		{`{"max_price":{"amount":15900,"currency":"EUR"}}`, []string{"exemple-1"}},
		{`{"max_price":{"amount":15899,"currency":"EUR"}}`, []string{}},
		{`{"max_price":{"amount":23990,"currency":"EUR"}}`, []string{"exemple-1", "exemple-2"}},
		{`{"max_price":{"amount":20000,"currency":"USD"}}`, []string{}},
	}
	for _, c := range cases {
		if got := ids(searchListings(t, c.criteria)); !slices.Equal(got, c.want) {
			t.Errorf("%s : %v, attendu %v", c.criteria, got, c.want)
		}
	}
}

// ids rend les ids des annonces, dans l'ordre de la sortie.
func ids(listings []contract.Listing) []string {
	out := []string{}
	for _, l := range listings {
		out = append(out, l.ID)
	}
	return out
}

func TestSearchStopsAtLimit(t *testing.T) {
	cases := []struct {
		criteria string
		want     []string
	}{
		{`{"limit":1}`, []string{"exemple-1"}},
		{`{"limit":2}`, []string{"exemple-1", "exemple-2"}},
		{`{"limit":3}`, []string{"exemple-1", "exemple-2", "exemple-3"}},
		// La limite compte les annonces écrites, pas celles que les critères écartent.
		{`{"capacity_gb_min":12000,"limit":1}`, []string{"exemple-2"}},
	}
	for _, c := range cases {
		if got := ids(searchListings(t, c.criteria)); !slices.Equal(got, c.want) {
			t.Errorf("%s : %v, attendu %v", c.criteria, got, c.want)
		}
	}
}

func TestGetReturnsListingOrNotFound(t *testing.T) {
	for _, want := range searchListings(t, `{}`) {
		code, out, errOut := call(t, "get", `{"id":"`+want.ID+`"}`)
		if code != contract.ExitOK {
			t.Fatalf("get %q : code %d, stderr %q", want.ID, code, errOut)
		}
		got, err := contract.DecodeListing(bytes.TrimSuffix([]byte(out), []byte("\n")))
		if err != nil {
			t.Fatalf("get %q refusé par le contrat : %v", want.ID, err)
		}
		if strings.Count(out, "\n") != 1 || got.ID != want.ID || got.Title != want.Title || got.Price != want.Price {
			t.Errorf("get %q = %q, attendu la même annonce que search", want.ID, out)
		}
	}
	code, out, errOut := call(t, "get", `{"id":"absent"}`)
	if code != contract.ExitNotFound || out != "" {
		t.Errorf("id inconnu : code %d, stdout %q ; attendu %d et rien", code, out, contract.ExitNotFound)
	}
	if !strings.Contains(errOut, "introuvable") {
		t.Errorf("id inconnu : stderr %q ne dit pas introuvable", errOut)
	}
}

func TestBadInputExitsTwo(t *testing.T) {
	cases := []struct {
		name, op, input, message string
	}{
		{"opération inconnue", "delete", `{}`, "opération inconnue"},
		{"recherche non JSON", "search", `pas du json`, "JSON illisible"},
		{"lecture non JSON", "get", `{"id":`, "JSON illisible"},
		{"critères hors contrat", "search", `{"limit":5000}`, "limit"},
		{"lecture sans id", "get", `{}`, "champ id vide"},
	}
	for _, c := range cases {
		code, out, errOut := call(t, c.op, c.input)
		if code != contract.ExitBadInput {
			t.Errorf("%s : code %d, attendu %d", c.name, code, contract.ExitBadInput)
		}
		if out != "" {
			t.Errorf("%s : stdout %q, attendu vide", c.name, out)
		}
		if !strings.Contains(errOut, c.message) {
			t.Errorf("%s : stderr %q ne contient pas %q", c.name, errOut, c.message)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run(nil, strings.NewReader(""), &stdout, &stderr); code != contract.ExitBadInput || !strings.Contains(stderr.String(), "usage") {
		t.Errorf("sans opération : code %d, stderr %q", code, stderr.String())
	}
}
