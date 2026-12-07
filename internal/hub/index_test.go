package hub

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestLoadRepositoryIndex(t *testing.T) {
	f, err := os.Open("../../hub/index.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	idx, err := Load(f)
	if err != nil {
		t.Fatalf("hub/index.json refused: %v", err)
	}
	if idx.Version != 1 {
		t.Errorf("version %d, want 1", idx.Version)
	}
}

// entry is a valid entry, in the format of the contract's example.
const entry = `{"name":"my-shop","repo":"https://github.com/example/my-shop-connector","contract":"1.0","shop":"My shop","description":"Hard drive listings from My shop"}`

func TestLoadAcceptsValidEntries(t *testing.T) {
	other := strings.NewReplacer(`"my-shop"`, `"other-shop"`, `"1.0"`, `"1.3"`).Replace(entry)
	idx, err := Load(strings.NewReader(`{"version":1,"connectors":[` + entry + `,` + other + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Entry{
		Name:        "my-shop",
		Repo:        "https://github.com/example/my-shop-connector",
		Contract:    "1.0",
		Shop:        "My shop",
		Description: "Hard drive listings from My shop",
	}
	if len(idx.Connectors) != 2 || idx.Connectors[0] != want || idx.Connectors[1].Name != "other-shop" {
		t.Errorf("index read: %+v", idx)
	}
}

func TestLoadRejectsBadEntries(t *testing.T) {
	with := func(old, repl string) string { return strings.Replace(entry, old, repl, 1) }
	cases := []struct {
		name, index, message string
	}{
		{"version 2", `{"version":2,"connectors":[]}`, "version"},
		{"missing version", `{"connectors":[]}`, "version"},
		{"duplicate name", `{"version":1,"connectors":[` + entry + `,` + entry + `]}`, "duplicate"},
		{"name with capitals", `{"version":1,"connectors":[` + with(`"my-shop"`, `"My-Shop"`) + `]}`, "name"},
		{"empty name", `{"version":1,"connectors":[` + with(`"my-shop"`, `""`) + `]}`, "name"},
		{"http repository", `{"version":1,"connectors":[` + with(`"https://`, `"http://`) + `]}`, "repo"},
		{"repository without host", `{"version":1,"connectors":[` + with(`"https://github.com/example/my-shop-connector"`, `"https:///path"`) + `]}`, "repo"},
		{"repository with credentials", `{"version":1,"connectors":[` + with(`"https://`, `"https://me:secret@`) + `]}`, "repo"},
		{"unreadable contract", `{"version":1,"connectors":[` + with(`"1.0"`, `"one"`) + `]}`, "contract"},
		{"empty shop", `{"version":1,"connectors":[` + with(`"My shop"`, `""`) + `]}`, "shop"},
		{"shop made of spaces", `{"version":1,"connectors":[` + with(`"My shop"`, `"   "`) + `]}`, "shop"},
		{"unknown key", `{"version":1,"connectors":[` + with(`"shop"`, `"shops"`) + `]}`, "JSON"},
		{"unreadable JSON", `{"version":1,`, "JSON"},
		{"data after the index", `{"version":1,"connectors":[]} {}`, "after"},
	}
	for _, c := range cases {
		_, err := Load(strings.NewReader(c.index))
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.message) {
			t.Errorf("%s: error %q does not contain %q", c.name, err, c.message)
		}
	}
}

func TestLoadNamesTheFaultyEntry(t *testing.T) {
	bad := strings.Replace(entry, `"my-shop"`, `"other"`, 1)
	bad = strings.Replace(bad, `"My shop"`, `""`, 1)
	_, err := Load(strings.NewReader(`{"version":1,"connectors":[` + entry + `,` + bad + `]}`))
	if err == nil || !strings.Contains(err.Error(), "entry 2") || !strings.Contains(err.Error(), `"other"`) {
		t.Errorf("error %v: want entry 2 and its name", err)
	}
}

func TestRepositoryIndexListsEbay(t *testing.T) {
	f, err := os.Open("../../hub/index.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	idx, err := Load(f)
	if err != nil {
		t.Fatalf("hub/index.json refused: %v", err)
	}
	want := Entry{
		Name:        "ebay",
		Repo:        "https://github.com/MorganKryze/HDDataTracker",
		Contract:    "1.0",
		Shop:        "eBay France",
		Description: "eBay France listings through the official Browse API",
	}
	if !slices.Contains(idx.Connectors, want) {
		t.Errorf("ebay entry missing or not %+v: %+v", want, idx.Connectors)
	}
}
