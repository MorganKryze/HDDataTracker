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
		t.Fatalf("hub/index.json refusé : %v", err)
	}
	if idx.Version != 1 {
		t.Errorf("version %d, attendu 1", idx.Version)
	}
}

// entry est une entrée valide, au format de l'exemple du contrat.
const entry = `{"name":"ma-boutique","repo":"https://github.com/exemple/ma-boutique-connector","contract":"1.0","shop":"Ma boutique","description":"Annonces de disques durs de Ma boutique"}`

func TestLoadAcceptsValidEntries(t *testing.T) {
	other := strings.NewReplacer(`"ma-boutique"`, `"autre-boutique"`, `"1.0"`, `"1.3"`).Replace(entry)
	idx, err := Load(strings.NewReader(`{"version":1,"connectors":[` + entry + `,` + other + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Entry{
		Name:        "ma-boutique",
		Repo:        "https://github.com/exemple/ma-boutique-connector",
		Contract:    "1.0",
		Shop:        "Ma boutique",
		Description: "Annonces de disques durs de Ma boutique",
	}
	if len(idx.Connectors) != 2 || idx.Connectors[0] != want || idx.Connectors[1].Name != "autre-boutique" {
		t.Errorf("index lu : %+v", idx)
	}
}

func TestLoadRejectsBadEntries(t *testing.T) {
	with := func(old, repl string) string { return strings.Replace(entry, old, repl, 1) }
	cases := []struct {
		name, index, message string
	}{
		{"version 2", `{"version":2,"connectors":[]}`, "version"},
		{"version absente", `{"connectors":[]}`, "version"},
		{"nom en double", `{"version":1,"connectors":[` + entry + `,` + entry + `]}`, "en double"},
		{"nom avec majuscules", `{"version":1,"connectors":[` + with(`"ma-boutique"`, `"Ma-Boutique"`) + `]}`, "name"},
		{"nom vide", `{"version":1,"connectors":[` + with(`"ma-boutique"`, `""`) + `]}`, "name"},
		{"dépôt en http", `{"version":1,"connectors":[` + with(`"https://`, `"http://`) + `]}`, "repo"},
		{"dépôt sans hôte", `{"version":1,"connectors":[` + with(`"https://github.com/exemple/ma-boutique-connector"`, `"https:///chemin"`) + `]}`, "repo"},
		{"dépôt avec identifiants", `{"version":1,"connectors":[` + with(`"https://`, `"https://moi:secret@`) + `]}`, "repo"},
		{"contrat illisible", `{"version":1,"connectors":[` + with(`"1.0"`, `"un"`) + `]}`, "contract"},
		{"boutique vide", `{"version":1,"connectors":[` + with(`"Ma boutique"`, `""`) + `]}`, "shop"},
		{"boutique faite d'espaces", `{"version":1,"connectors":[` + with(`"Ma boutique"`, `"   "`) + `]}`, "shop"},
		{"clé inconnue", `{"version":1,"connectors":[` + with(`"shop"`, `"shops"`) + `]}`, "JSON"},
		{"JSON illisible", `{"version":1,`, "JSON"},
		{"données après l'index", `{"version":1,"connectors":[]} {}`, "après"},
	}
	for _, c := range cases {
		_, err := Load(strings.NewReader(c.index))
		if err == nil {
			t.Errorf("%s : accepté", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.message) {
			t.Errorf("%s : erreur %q ne contient pas %q", c.name, err, c.message)
		}
	}
}

func TestLoadNamesTheFaultyEntry(t *testing.T) {
	bad := strings.Replace(entry, `"ma-boutique"`, `"autre"`, 1)
	bad = strings.Replace(bad, `"Ma boutique"`, `""`, 1)
	_, err := Load(strings.NewReader(`{"version":1,"connectors":[` + entry + `,` + bad + `]}`))
	if err == nil || !strings.Contains(err.Error(), "entrée 2") || !strings.Contains(err.Error(), `"autre"`) {
		t.Errorf("erreur %v : attendu l'entrée 2 et son nom", err)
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
		t.Fatalf("hub/index.json refusé : %v", err)
	}
	want := Entry{
		Name:        "ebay",
		Repo:        "https://github.com/MorganKryze/HDDataTracker",
		Contract:    "1.0",
		Shop:        "eBay France",
		Description: "Annonces eBay France par l'API Browse officielle",
	}
	if !slices.Contains(idx.Connectors, want) {
		t.Errorf("entrée ebay absente ou différente de %+v : %+v", want, idx.Connectors)
	}
}
