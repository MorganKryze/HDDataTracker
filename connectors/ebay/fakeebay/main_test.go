package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

const tokenPath = "/identity/v1/oauth2/token"

// fetchToken demande un jeton au faux eBay avec les identifiants donnés.
func fetchToken(t *testing.T, srv *httptest.Server, id, secret string) *http.Response {
	t.Helper()
	form := url.Values{"grant_type": {"client_credentials"}, "scope": {"https://api.ebay.com/oauth/api_scope"}}
	req, err := http.NewRequest(http.MethodPost, srv.URL+tokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(id, secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// apiGet appelle path sous l'API Browse du faux eBay, avec un jeton obtenu par demo/demo.
func apiGet(t *testing.T, srv *httptest.Server, path string, v any) int {
	t.Helper()
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(fetchToken(t, srv, "demo", "demo").Body).Decode(&tok); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/buy/browse/v1"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("%s : réponse illisible : %v", path, err)
	}
	return resp.StatusCode
}

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(newHandler())
	t.Cleanup(srv.Close)
	return srv
}

func TestTokenAcceptsAnyNonEmptyCredentials(t *testing.T) {
	srv := newTestServer(t)
	for _, tc := range []struct {
		name, id, secret string
		want             int
	}{
		{"identifiants factices", "demo", "demo", http.StatusOK},
		{"autres identifiants", "n-importe-quoi", "x", http.StatusOK},
		{"identifiant vide", "", "demo", http.StatusUnauthorized},
		{"secret vide", "demo", "", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := fetchToken(t, srv, tc.id, tc.secret)
			if resp.StatusCode != tc.want {
				t.Fatalf("statut %d, attendu %d", resp.StatusCode, tc.want)
			}
			if tc.want != http.StatusOK {
				return
			}
			var tok struct {
				AccessToken string `json:"access_token"`
				TokenType   string `json:"token_type"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil || tok.AccessToken == "" {
				t.Fatalf("jeton absent (%v)", err)
			}
		})
	}
}

func TestBrowseRefusesAMissingToken(t *testing.T) {
	srv := newTestServer(t)
	resp, err := srv.Client().Get(srv.URL + "/buy/browse/v1/item_summary/search?q=NAS")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("sans jeton : statut %d, attendu 401", resp.StatusCode)
	}
}

type page struct {
	Total         int              `json:"total"`
	Limit         int              `json:"limit"`
	Offset        int              `json:"offset"`
	Next          string           `json:"next"`
	ItemSummaries []map[string]any `json:"itemSummaries"`
}

func TestSearchPaginates(t *testing.T) {
	srv := newTestServer(t)
	var ids []string
	for offset, want := range map[string]struct {
		n    int
		next bool
	}{"0": {8, true}, "8": {8, true}, "16": {4, false}} {
		var p page
		if code := apiGet(t, srv, "/item_summary/search?q=NAS&limit=8&offset="+offset, &p); code != http.StatusOK {
			t.Fatalf("offset %s : statut %d", offset, code)
		}
		if p.Total != 20 || len(p.ItemSummaries) != want.n || (p.Next != "") != want.next {
			t.Errorf("offset %s : total %d, %d annonces, next %q ; attendu 20, %d, next %v", offset, p.Total, len(p.ItemSummaries), p.Next, want.n, want.next)
		}
		for _, it := range p.ItemSummaries {
			id, _ := it["itemId"].(string)
			if slices.Contains(ids, id) {
				t.Errorf("id %q sur deux pages", id)
			}
			ids = append(ids, id)
		}
	}
	if len(ids) != 20 {
		t.Errorf("%d annonces en tout, attendu 20", len(ids))
	}
}

func TestSearchRefusesABadLimit(t *testing.T) {
	srv := newTestServer(t)
	var body map[string]any
	for _, q := range []string{"limit=0", "limit=201", "limit=abc", "offset=-1"} {
		if code := apiGet(t, srv, "/item_summary/search?q=NAS&"+q, &body); code != http.StatusBadRequest {
			t.Errorf("%s : statut %d, attendu 400", q, code)
		}
	}
}

// TestListingsCoverTheDemoCases tient les cas que la démonstration doit montrer : les familles
// de disques NAS, deux SMR, deux livraisons inconnues et un lot.
func TestListingsCoverTheDemoCases(t *testing.T) {
	srv := newTestServer(t)
	var p page
	apiGet(t, srv, "/item_summary/search?q=NAS&limit=200", &p)
	var titles []string
	noShipping, lots := 0, 0
	for _, it := range p.ItemSummaries {
		title, _ := it["title"].(string)
		titles = append(titles, title)
		if !hasShippingCost(it) {
			noShipping++
		}
		if strings.HasPrefix(title, "Lot ") {
			lots++
		}
	}
	all := strings.Join(titles, "\n")
	for _, family := range []string{"WD Red Plus", "IronWolf Pro", "Exos", "Ultrastar", "N300", "WD60EFAX", "WD40EFAX"} {
		if !strings.Contains(all, family) {
			t.Errorf("aucune annonce %s", family)
		}
	}
	if noShipping != 2 || lots != 1 {
		t.Errorf("%d annonces sans livraison connue et %d lots, attendu 2 et 1", noShipping, lots)
	}
}

func hasShippingCost(it map[string]any) bool {
	opts, _ := it["shippingOptions"].([]any)
	for _, o := range opts {
		if m, _ := o.(map[string]any); m["shippingCost"] != nil {
			return true
		}
	}
	return false
}

func TestGetItem(t *testing.T) {
	srv := newTestServer(t)
	var p page
	apiGet(t, srv, "/item_summary/search?q=NAS&limit=1", &p)
	id := p.ItemSummaries[0]["itemId"].(string)

	var item map[string]any
	if code := apiGet(t, srv, "/item/"+url.PathEscape(id), &item); code != http.StatusOK {
		t.Fatalf("lecture de %q : statut %d", id, code)
	}
	if item["itemId"] != id || item["mpn"] == nil {
		t.Errorf("lecture de %q : itemId %v, mpn %v", id, item["itemId"], item["mpn"])
	}

	var notFound struct {
		Errors []struct {
			ErrorID int `json:"errorId"`
		} `json:"errors"`
	}
	if code := apiGet(t, srv, "/item/"+url.PathEscape("v1|999999999999|0"), &notFound); code != http.StatusNotFound {
		t.Fatalf("id inconnu : statut %d, attendu 404", code)
	}
	if len(notFound.Errors) != 1 || notFound.Errors[0].ErrorID != 11001 {
		t.Errorf("id inconnu : erreurs %+v, attendu errorId 11001", notFound.Errors)
	}
}

func TestListenIsLoopbackOnly(t *testing.T) {
	ln, err := listen()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() {
		t.Errorf("listening on %v, expected a loopback address only", ln.Addr())
	}
}

func TestRunGivesTheLocalAddressToTheCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run([]string{"sh", "-c", `printf '%s' "$EBAY_DEMO_BASE_URL"`}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code %d, stderr %q", code, errOut.String())
	}
	if !regexp.MustCompile(`^http://127\.0\.0\.1:[0-9]+$`).MatchString(out.String()) {
		t.Errorf("adresse %q, attendu http://127.0.0.1:<port>", out.String())
	}

	if code := run([]string{"sh", "-c", "exit 3"}, &out, &errOut); code != 3 {
		t.Errorf("code %d, attendu le code 3 de la commande", code)
	}
}

// demoEnv est l'environnement du test sans aucune variable EBAY_ : une vraie clé ne part
// jamais vers le faux eBay. Les identifiants factices s'ajoutent ensuite.
func demoEnv(extra ...string) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "EBAY_") })
	return append(env, extra...)
}

// goBuild compile pkg dans dir et rend le chemin du binaire.
func goBuild(t *testing.T, dir, out string, args ...string) string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("go introuvable : la démonstration n'est pas vérifiable : %v", err)
	}
	path := filepath.Join(dir, out)
	cmd := exec.Command(goBin, append([]string{"build", "-o", path}, args...)...)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %v : %v\n%s", args, err, b)
	}
	return path
}

// TestDemoBuild refait make ebay-demo : le connecteur construit avec le tag ebaydemo, vérifié
// par la CLI contre le faux eBay, doit être conforme sans aucun identifiant dans
// l'environnement ; il refuse toute autre adresse.
func TestDemoBuild(t *testing.T) {
	dir := t.TempDir()
	core := goBuild(t, dir, "hddatatracker", "github.com/MorganKryze/HDDataTracker/cmd/hddatatracker")
	demo := goBuild(t, dir, "ebay-demo", "-tags", "ebaydemo", "github.com/MorganKryze/HDDataTracker/connectors/ebay")
	fake := goBuild(t, dir, "fakeebay", "github.com/MorganKryze/HDDataTracker/connectors/ebay/fakeebay")

	t.Run("conforme", func(t *testing.T) {
		cmd := exec.Command(fake, core, "connector", "check", demo)
		cmd.Env = demoEnv()
		out, err := cmd.CombinedOutput()
		// « : non conforme » ne passe pas : le verdict attendu suit directement les deux-points.
		if err != nil || !strings.Contains(string(out), ": conforme au contrat") {
			t.Fatalf("vérification : %v\n%s", err, out)
		}
	})

	t.Run("adresse refusée", func(t *testing.T) {
		for _, base := range []string{
			"", "http://example.com:8080", "https://127.0.0.1:8080", "http://localhost:8080",
			"http://127.0.0.1", "http://127.0.0.1:0", "http://127.0.0.1:70000", "http://127.0.0.1:8080/x",
			"http://user@127.0.0.1:8080", "http://127.0.0.1:8080@example.com", "http://127.0.0.10:8080",
		} {
			cmd := exec.Command(demo, "search")
			cmd.Env = demoEnv("EBAY_DEMO_BASE_URL=" + base)
			cmd.Stdin = strings.NewReader(`{"query":"NAS"}`)
			var errOut bytes.Buffer
			cmd.Stderr = &errOut
			err := cmd.Run()
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != 2 {
				t.Errorf("%q : %v, attendu le code 2", base, err)
			}
			if !strings.Contains(errOut.String(), "EBAY_DEMO_BASE_URL") {
				t.Errorf("%q : stderr %q ne nomme pas la variable", base, errOut.String())
			}
		}
	})
	t.Run("describe sans identifiants", func(t *testing.T) {
		cmd := exec.Command(demo, "describe")
		cmd.Env = demoEnv()
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("describe : %v", err)
		}
		var d struct {
			Env []struct {
				Name string `json:"name"`
			} `json:"env"`
		}
		if err := json.Unmarshal(out, &d); err != nil {
			t.Fatalf("describe illisible : %v\n%s", err, out)
		}
		var names []string
		for _, e := range d.Env {
			names = append(names, e.Name)
		}
		// Une variable déclarée serait transmise par le cœur : la clé partirait vers le faux eBay.
		if !slices.Equal(names, []string{"EBAY_DEMO_BASE_URL"}) {
			t.Errorf("describe déclare %v, attendu EBAY_DEMO_BASE_URL seulement", names)
		}
	})

	t.Run("clé de l'environnement jamais envoyée", func(t *testing.T) {
		const id, secret = "valeur-temoin-id", "valeur-temoin-secret"
		var mu sync.Mutex
		var sent []string
		handler := newHandler()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			sent = append(sent, r.Header.Get("Authorization"))
			mu.Unlock()
			handler.ServeHTTP(w, r)
		}))
		defer srv.Close()

		cmd := exec.Command(demo, "search")
		cmd.Env = demoEnv("EBAY_CLIENT_ID="+id, "EBAY_CLIENT_SECRET="+secret, "EBAY_DEMO_BASE_URL="+srv.URL)
		cmd.Stdin = strings.NewReader(`{"query":"NAS","limit":1}`)
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			t.Fatalf("search : %v ; stderr %q", err, errOut.String())
		}
		mu.Lock()
		defer mu.Unlock()
		if len(sent) == 0 {
			t.Fatal("aucun appel reçu par le faux eBay")
		}
		basic := 0
		for _, auth := range sent {
			raw, ok := strings.CutPrefix(auth, "Basic ")
			if !ok {
				continue
			}
			basic++
			dec, err := base64.StdEncoding.DecodeString(raw)
			if err != nil || string(dec) != "demo:demo" {
				t.Errorf("token request sent credentials %q (%v), expected exactly demo:demo", dec, err)
			}
		}
		if basic == 0 {
			t.Error("no token request with Basic credentials reached the fake eBay")
		}
		if strings.Contains(out.String()+errOut.String(), "valeur-temoin") {
			t.Errorf("la clé apparaît dans la sortie : stdout %q, stderr %q", out.String(), errOut.String())
		}
	})
}
