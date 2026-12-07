package main

import (
	"bufio"
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// call runs an operation of the template as the core would and returns the code, stdout and stderr.
func call(t *testing.T, op, input string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run([]string{op}, strings.NewReader(input), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// searchListings runs a search, checks each line against the contract and returns the listings.
func searchListings(t *testing.T, criteria string) []contract.Listing {
	t.Helper()
	code, out, errOut := call(t, "search", criteria)
	if code != contract.ExitOK {
		t.Fatalf("search %s: code %d, stderr %q", criteria, code, errOut)
	}
	var listings []contract.Listing
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for n := 1; sc.Scan(); n++ {
		l, err := contract.DecodeListing(sc.Bytes())
		if err != nil {
			t.Fatalf("line %d refused by the contract: %v (%s)", n, err, sc.Text())
		}
		if seen[l.ID] {
			t.Fatalf("line %d: id %q already received", n, l.ID)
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
		t.Fatalf("describe refused by the contract: %v", err)
	}
	if d.Name != "template-go" {
		t.Errorf("name = %q, want template-go", d.Name)
	}
	if d.RequiresKey() {
		t.Errorf("the template must require no variable: %+v", d.Env)
	}
	for _, k := range []string{"query", "capacity_gb_min", "capacity_gb_max", "conditions", "max_price", "limit"} {
		if !strings.Contains(strings.Join(d.Criteria, ","), k) {
			t.Errorf("criterion %q not declared: %v", k, d.Criteria)
		}
	}
}

func TestSearchLinesAreValidListings(t *testing.T) {
	listings := searchListings(t, `{}`)
	if len(listings) != 3 {
		t.Fatalf("%d listings, want the 3 samples", len(listings))
	}
	var unknownShipping, used bool
	for _, l := range listings {
		unknownShipping = unknownShipping || l.Shipping == nil
		used = used || l.Condition == contract.ConditionUsed
	}
	if !unknownShipping || !used {
		t.Errorf("the samples must show an unknown shipping (%v) and a used drive (%v)", unknownShipping, used)
	}
	// The criteria `connector check` sends by default must find listings.
	if got := searchListings(t, `{"query":"NAS hard drive","ship_to":"FR","limit":5}`); len(got) == 0 {
		t.Error("the default search of the check returns nothing")
	}
}

func TestSearchAppliesCriteria(t *testing.T) {
	// Samples: example-1 used IronWolf 8TB at 159.00 EUR, example-2 new WD Red 12TB at 239.90 EUR,
	// example-3 refurbished Toshiba 16TB at 319.90 EUR. Bounds are inclusive.
	cases := []struct {
		criteria string
		want     []string
	}{
		{`{"query":"ironwolf"}`, []string{"example-1"}},
		{`{"query":"IronWolf 8"}`, []string{"example-1"}},
		// Every word must be in the title: one word present is not enough.
		{`{"query":"ironwolf toshiba"}`, []string{}},
		{`{"capacity_gb_min":12000}`, []string{"example-2", "example-3"}},
		{`{"capacity_gb_max":12000}`, []string{"example-1", "example-2"}},
		{`{"capacity_gb_min":12000,"capacity_gb_max":12000}`, []string{"example-2"}},
		{`{"conditions":["used"]}`, []string{"example-1"}},
		{`{"conditions":["new","refurbished"]}`, []string{"example-2", "example-3"}},
		{`{"max_price":{"amount":15900,"currency":"EUR"}}`, []string{"example-1"}},
		{`{"max_price":{"amount":15899,"currency":"EUR"}}`, []string{}},
		{`{"max_price":{"amount":23990,"currency":"EUR"}}`, []string{"example-1", "example-2"}},
		{`{"max_price":{"amount":20000,"currency":"USD"}}`, []string{}},
	}
	for _, c := range cases {
		if got := ids(searchListings(t, c.criteria)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.criteria, got, c.want)
		}
	}
}

// ids returns the ids of the listings, in output order.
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
		{`{"limit":1}`, []string{"example-1"}},
		{`{"limit":2}`, []string{"example-1", "example-2"}},
		{`{"limit":3}`, []string{"example-1", "example-2", "example-3"}},
		// The limit counts the listings written, not the ones the criteria exclude.
		{`{"capacity_gb_min":12000,"limit":1}`, []string{"example-2"}},
	}
	for _, c := range cases {
		if got := ids(searchListings(t, c.criteria)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.criteria, got, c.want)
		}
	}
}

func TestGetReturnsListingOrNotFound(t *testing.T) {
	for _, want := range searchListings(t, `{}`) {
		code, out, errOut := call(t, "get", `{"id":"`+want.ID+`"}`)
		if code != contract.ExitOK {
			t.Fatalf("get %q: code %d, stderr %q", want.ID, code, errOut)
		}
		got, err := contract.DecodeListing(bytes.TrimSuffix([]byte(out), []byte("\n")))
		if err != nil {
			t.Fatalf("get %q refused by the contract: %v", want.ID, err)
		}
		if strings.Count(out, "\n") != 1 || got.ID != want.ID || got.Title != want.Title || got.Price != want.Price {
			t.Errorf("get %q = %q, want the same listing as search", want.ID, out)
		}
	}
	code, out, errOut := call(t, "get", `{"id":"absent"}`)
	if code != contract.ExitNotFound || out != "" {
		t.Errorf("unknown id: code %d, stdout %q; want %d and nothing", code, out, contract.ExitNotFound)
	}
	if !strings.Contains(errOut, "not found") {
		t.Errorf("unknown id: stderr %q does not say not found", errOut)
	}
}

func TestBadInputExitsTwo(t *testing.T) {
	cases := []struct {
		name, op, input, message string
	}{
		{"unknown operation", "delete", `{}`, "unknown operation"},
		{"search not JSON", "search", `not json`, "unreadable JSON"},
		{"get not JSON", "get", `{"id":`, "unreadable JSON"},
		{"criteria outside the contract", "search", `{"limit":5000}`, "limit"},
		{"get without id", "get", `{}`, "field id: empty"},
	}
	for _, c := range cases {
		code, out, errOut := call(t, c.op, c.input)
		if code != contract.ExitBadInput {
			t.Errorf("%s: code %d, want %d", c.name, code, contract.ExitBadInput)
		}
		if out != "" {
			t.Errorf("%s: stdout %q, want empty", c.name, out)
		}
		if !strings.Contains(errOut, c.message) {
			t.Errorf("%s: stderr %q does not contain %q", c.name, errOut, c.message)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run(nil, strings.NewReader(""), &stdout, &stderr); code != contract.ExitBadInput || !strings.Contains(stderr.String(), "usage") {
		t.Errorf("without operation: code %d, stderr %q", code, stderr.String())
	}
}
