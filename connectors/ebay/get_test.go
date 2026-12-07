package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MorganKryze/HDDataTracker/contract"
)

const itemID = "v1|110000000003|0"

// getInput est la demande de lecture de l'article d'exemple.
const getInput = `{"id":"v1|110000000003|0"}`

// itemFixture sert le jeton et item sur la lecture d'article.
func itemFixture(t *testing.T, item http.HandlerFunc) *fake {
	t.Helper()
	return newFake(t, map[string]http.HandlerFunc{
		"/token": serveFile(t, "token.json", http.StatusOK),
		"/item/": item,
	})
}

// changedItemJSON is the sample item after change.
func changedItemJSON(t *testing.T, change func(map[string]any)) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "item.json"))
	if err != nil {
		t.Fatal(err)
	}
	var item map[string]any
	if err := json.Unmarshal(raw, &item); err != nil {
		t.Fatal(err)
	}
	change(item)
	body, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// changedItem serves the sample item after change, with status 200.
func changedItem(t *testing.T, change func(map[string]any)) http.HandlerFunc {
	t.Helper()
	body := changedItemJSON(t, change)
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}
}

// noCall vérifie que le faux eBay n'a reçu aucun appel.
func noCall(t *testing.T, f *fake) {
	t.Helper()
	for _, p := range paths {
		if n := f.count(p); n != 0 {
			t.Errorf("%d appels sur %s", n, p)
		}
	}
}

func TestGetReturnsTheListing(t *testing.T) {
	var mu sync.Mutex
	var seen []*http.Request
	item := serveFile(t, "item.json", http.StatusOK)
	f := itemFixture(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r)
		mu.Unlock()
		item(w, r)
	})
	code, out, errOut := call(t, f.cfg, "get", getInput)
	if code != contract.ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 {
		t.Fatalf("%d lectures, attendu 1", len(seen))
	}
	r := seen[0]
	if got := r.URL.EscapedPath(); got != "/item/v1%7C110000000003%7C0" {
		t.Errorf("chemin %q, attendu /item/v1%%7C110000000003%%7C0", got)
	}
	if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+testToken {
		t.Error("lecture : méthode ou jeton Bearer faux")
	}
	for h, want := range map[string]string{
		"X-EBAY-C-MARKETPLACE-ID": "EBAY_FR",
		"X-EBAY-C-ENDUSERCTX":     "contextualLocation=country%3DFR",
	} {
		if got := r.Header.Get(h); got != want {
			t.Errorf("en-tête %s = %q, attendu %q", h, got, want)
		}
	}

	var lines []contract.Listing
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		l, err := contract.DecodeListing(sc.Bytes())
		if err != nil {
			t.Fatalf("ligne refusée par le contrat : %v (%s)", err, sc.Text())
		}
		lines = append(lines, l)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("lecture de stdout : %v", err)
	}
	if len(lines) != 1 {
		t.Fatalf("%d lignes, attendu 1 : %q", len(lines), out)
	}
	l := lines[0]
	if l.ID != itemID || l.Availability != "limited" || l.Brand != "Seagate" || l.Model != "ST12000VN0008" {
		t.Errorf("annonce %+v ; attendu id %s, limited, Seagate, ST12000VN0008", l, itemID)
	}
	if strings.Contains(out, "seller") || strings.Contains(out, "vendeur-exemple") {
		t.Errorf("le vendeur est émis : %s", out)
	}
}

func TestGetNotFoundExitsThree(t *testing.T) {
	f := itemFixture(t, serveFile(t, "error_404.json", http.StatusNotFound))
	code, out, errOut := call(t, f.cfg, "get", getInput)
	if code != contract.ExitNotFound || out != "" {
		t.Errorf("code %d, stdout %q ; attendu %d et rien (stderr %q)", code, out, contract.ExitNotFound, errOut)
	}
	if n := f.count("/item/"); n != 1 {
		t.Errorf("%d lectures, attendu 1", n)
	}
}

func TestGetIdOutsideEbayFormIsNotFoundWithoutCall(t *testing.T) {
	for _, id := range []string{"hddatatracker-check-absent", "v1|abc|0", "v1|1|0|2", "v1|1"} {
		t.Run(id, func(t *testing.T) {
			f := itemFixture(t, serveFile(t, "item.json", http.StatusOK))
			input, err := json.Marshal(contract.GetRequest{ID: id})
			if err != nil {
				t.Fatal(err)
			}
			code, out, errOut := call(t, f.cfg, "get", string(input))
			if code != contract.ExitNotFound || out != "" {
				t.Errorf("code %d, stdout %q ; attendu %d et rien (stderr %q)", code, out, contract.ExitNotFound, errOut)
			}
			noCall(t, f)
		})
	}
}

// invisibleTitle puts a zero-width space in the item title, which the contract refuses.
func invisibleTitle(item map[string]any) { item["title"] = "Disque dur NAS\u200b 12 To" }

// getFailure is a failed read: the fake eBay routes and the expected code.
type getFailure struct {
	name   string
	routes func(t *testing.T) map[string]http.HandlerFunc
	code   int
}

func getFailures() []getFailure {
	return []getFailure{
		{"lecture 400", withItem(func(t *testing.T) http.HandlerFunc {
			return serveFile(t, "error_500.json", http.StatusBadRequest)
		}), contract.ExitError},
		{"lecture 401", withItem(func(t *testing.T) http.HandlerFunc {
			return serveFile(t, "error_500.json", http.StatusUnauthorized)
		}), contract.ExitError},
		{"lecture 403", withItem(func(t *testing.T) http.HandlerFunc {
			return serveFile(t, "error_500.json", http.StatusForbidden)
		}), contract.ExitError},
		{"lecture 410", withItem(func(t *testing.T) http.HandlerFunc {
			return serveFile(t, "error_500.json", http.StatusGone)
		}), contract.ExitError},
		{"lecture 409 article à variantes", withItem(func(t *testing.T) http.HandlerFunc {
			return serveFile(t, "error_409.json", http.StatusConflict)
		}), contract.ExitError},
		{"lecture 500", withItem(func(t *testing.T) http.HandlerFunc {
			return serveFile(t, "error_500.json", http.StatusInternalServerError)
		}), contract.ExitError},
		{"lecture 429", withItem(func(t *testing.T) http.HandlerFunc {
			return serveFile(t, "error_429.json", http.StatusTooManyRequests)
		}), contract.ExitRateLimited},
		{"jeton refusé 401", func(t *testing.T) map[string]http.HandlerFunc {
			return map[string]http.HandlerFunc{
				"/token": serveFile(t, "token_invalid_client.json", http.StatusUnauthorized),
				"/item/": serveFile(t, "item.json", http.StatusOK),
			}
		}, contract.ExitNotConfigured},
		{"serveur bloqué", withItem(blocked), contract.ExitError},
		{"autre id renvoyé", withItem(func(t *testing.T) http.HandlerFunc {
			return changedItem(t, func(item map[string]any) { item["itemId"] = "v1|110000000004|0" })
		}), contract.ExitError},
		{"titre à espace invisible", withItem(func(t *testing.T) http.HandlerFunc {
			return changedItem(t, invisibleTitle)
		}), contract.ExitError},
	}
}

func TestGetOtherFailuresAreNeverNotFound(t *testing.T) {
	secrets := []string{testClientSecret, testClientID, testToken, "Basic ", "Bearer "}
	for _, c := range getFailures() {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t, c.routes(t))
			// Un délai de recherche bien plus long que la borne d'attente : une lecture qui le
			// prendrait à la place du sien dépasserait les 4 s sur le serveur bloqué.
			f.cfg.searchTimeout = 10 * time.Second
			start := time.Now()
			code, out, errOut := call(t, f.cfg, "get", getInput)
			if elapsed := time.Since(start); elapsed > 4*time.Second {
				t.Errorf("fini en %v, attendu moins de 4 s", elapsed)
			}
			if code == contract.ExitNotFound {
				t.Errorf("code %d : un échec de lecture passe pour une annonce disparue (stderr %q)", code, errOut)
			}
			if code != c.code || out != "" {
				t.Errorf("code %d, stdout %q ; attendu %d et rien (stderr %q)", code, out, c.code, errOut)
			}
			if errOut == "" {
				t.Error("stderr vide sur un échec")
			}
			for _, s := range secrets {
				if strings.Contains(errOut, s) {
					t.Errorf("stderr contient %q : %q", s, errOut)
				}
			}
		})
	}
}

// withItem sert le jeton d'exemple et item sur la lecture d'article.
func withItem(item func(t *testing.T) http.HandlerFunc) func(t *testing.T) map[string]http.HandlerFunc {
	return func(t *testing.T) map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{
			"/token": serveFile(t, "token.json", http.StatusOK),
			"/item/": item(t),
		}
	}
}

func TestGetWithoutKeyExitsFive(t *testing.T) {
	f := itemFixture(t, serveFile(t, "item.json", http.StatusOK))
	f.cfg.getenv = func(string) string { return "" }
	code, out, errOut := call(t, f.cfg, "get", getInput)
	if code != contract.ExitNotConfigured || out != "" {
		t.Errorf("code %d, stdout %q ; attendu %d et rien", code, out, contract.ExitNotConfigured)
	}
	if !strings.Contains(errOut, envClientID) || !strings.Contains(errOut, envClientSecret) {
		t.Errorf("stderr %q ne nomme pas les deux variables", errOut)
	}
	noCall(t, f)
}

// getBadInputs are read requests refused with code 2 before any call.
func getBadInputs() []struct{ name, input string } {
	return []struct{ name, input string }{
		{"empty id", `{"id":""}`},
		{"missing id", `{}`},
		{"stdin not JSON", `not json`},
		{"input of 1 MiB plus 1 byte", getInput + strings.Repeat(" ", maxInput+1-len(getInput))},
	}
}

func TestGetBadInputExitsTwo(t *testing.T) {
	for _, c := range getBadInputs() {
		t.Run(c.name, func(t *testing.T) {
			f := itemFixture(t, serveFile(t, "item.json", http.StatusOK))
			code, out, errOut := call(t, f.cfg, "get", c.input)
			if code != contract.ExitBadInput || out != "" {
				t.Errorf("code %d, stdout %q ; attendu %d et rien (stderr %q)", code, out, contract.ExitBadInput, errOut)
			}
			noCall(t, f)
		})
	}
}
