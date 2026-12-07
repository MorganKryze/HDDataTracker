package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/MorganKryze/HDDataTracker/contract"
)

const (
	testClientID     = "id-de-test"
	testClientSecret = "secret-de-test-0123456789"
	testToken        = "jeton-de-test-abcdef"
)

// paths sont les routes du faux eBay que les tests comptent.
var paths = []string{"/token", "/item_summary/search", "/item/"}

// fake est un faux eBay servi en TLS : cfg pointe dessus, et chaque appel est compté par route.
type fake struct {
	cfg    config
	mu     sync.Mutex
	counts map[string]int
}

// newFake sert routes sur un serveur TLS de test. Une route "/item/" couvre toutes les adresses
// qui commencent ainsi ; une adresse sans route répond 404.
func newFake(t *testing.T, routes map[string]http.HandlerFunc) *fake {
	t.Helper()
	f := &fake{counts: map[string]int{}}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Path
		if strings.HasPrefix(key, "/item/") {
			key = "/item/"
		}
		f.mu.Lock()
		f.counts[key]++
		f.mu.Unlock()
		h, ok := routes[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	env := map[string]string{envClientID: testClientID, envClientSecret: testClientSecret}
	f.cfg = config{
		getenv:        func(k string) string { return env[k] },
		tokenURL:      srv.URL + "/token",
		apiURL:        srv.URL,
		client:        newHTTPClient(srv.Client().Transport),
		searchTimeout: 500 * time.Millisecond,
		getTimeout:    500 * time.Millisecond,
	}
	return f
}

func (f *fake) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[path]
}

// serveFile répond avec une réponse d'exemple de testdata et le statut donné.
func serveFile(t *testing.T, name string, status int) http.HandlerFunc {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}
}

// call lance une opération comme le ferait le cœur et rend le code, stdout et stderr.
func call(t *testing.T, cfg config, op, input string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(context.Background(), []string{op}, strings.NewReader(input), &out, &errOut, cfg)
	return code, out.String(), errOut.String()
}

// searchFixture sert le jeton et la recherche d'exemple.
func searchFixture(t *testing.T) *fake {
	t.Helper()
	return newFake(t, map[string]http.HandlerFunc{
		"/token":               serveFile(t, "token.json", http.StatusOK),
		"/item_summary/search": serveFile(t, "search.json", http.StatusOK),
	})
}

// searchIDs lance une recherche qui doit réussir, vérifie chaque ligne avec le contrat et rend
// les ids dans l'ordre de la sortie, avec stdout et stderr.
func searchIDs(t *testing.T, cfg config, criteria string) (ids []string, stdout, stderr string) {
	t.Helper()
	code, out, errOut := call(t, cfg, "search", criteria)
	if code != contract.ExitOK {
		t.Fatalf("search %s : code %d, stderr %q", criteria, code, errOut)
	}
	ids = []string{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for n := 1; sc.Scan(); n++ {
		l, err := contract.DecodeListing(sc.Bytes())
		if err != nil {
			t.Fatalf("ligne %d refusée par le contrat : %v (%s)", n, err, sc.Text())
		}
		if slices.Contains(ids, l.ID) {
			t.Fatalf("ligne %d : id %q déjà écrit", n, l.ID)
		}
		ids = append(ids, l.ID)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("lecture de stdout : %v", err)
	}
	return ids, out, errOut
}

func TestDescribeIsValid(t *testing.T) {
	cfg := defaultConfig()
	cfg.getenv = func(k string) string {
		t.Errorf("describe lit la variable %s", k)
		return ""
	}
	code, out, errOut := call(t, cfg, "describe", "")
	if code != contract.ExitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	d, err := contract.DecodeDescription([]byte(out))
	if err != nil {
		t.Fatalf("describe refusé par le contrat : %v", err)
	}
	if d.Name != "ebay" || d.Contract != contract.Version {
		t.Errorf("nom %q, contrat %q", d.Name, d.Contract)
	}
	if want := []string{"query", "conditions", "max_price", "ship_to", "limit"}; !slices.Equal(d.Criteria, want) {
		t.Errorf("critères %v, attendu %v", d.Criteria, want)
	}
	if want := []contract.EnvVar{{Name: "EBAY_CLIENT_ID", Required: true}, {Name: "EBAY_CLIENT_SECRET", Required: true}}; !slices.Equal(d.Env, want) {
		t.Errorf("variables %+v, attendu %+v", d.Env, want)
	}
	if d.Limits != (contract.Limits{RequestsPerDay: 5000, MaxResults: 1000}) {
		t.Errorf("limites %+v, attendu 5000 requêtes et 1000 résultats", d.Limits)
	}
}

func TestSearchWithoutKeyExitsFive(t *testing.T) {
	values := map[string]string{envClientID: testClientID, envClientSecret: testClientSecret}
	for _, missing := range []string{envClientID, envClientSecret} {
		other := envClientID
		if missing == envClientID {
			other = envClientSecret
		}
		for _, empty := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s vide %v", missing, empty), func(t *testing.T) {
				f := searchFixture(t)
				env := map[string]string{other: values[other]}
				if empty {
					env[missing] = ""
				}
				f.cfg.getenv = func(k string) string { return env[k] }
				code, out, errOut := call(t, f.cfg, "search", `{"query":"12TB NAS"}`)
				if code != contract.ExitNotConfigured || out != "" {
					t.Fatalf("code %d, stdout %q ; attendu %d et rien", code, out, contract.ExitNotConfigured)
				}
				if !strings.Contains(errOut, missing) {
					t.Errorf("stderr %q ne nomme pas %s", errOut, missing)
				}
				if strings.Contains(errOut, values[other]) {
					t.Errorf("stderr montre la valeur de %s : %q", other, errOut)
				}
				for _, p := range paths {
					if n := f.count(p); n != 0 {
						t.Errorf("%d appels sur %s sans clé", n, p)
					}
				}
			})
		}
	}
	f := searchFixture(t)
	f.cfg.getenv = func(string) string { return "" }
	code, _, errOut := call(t, f.cfg, "search", `{"query":"12TB NAS"}`)
	if code != contract.ExitNotConfigured || !strings.Contains(errOut, envClientID) || !strings.Contains(errOut, envClientSecret) {
		t.Errorf("deux variables absentes : code %d, stderr %q", code, errOut)
	}
}

// seenRequest garde ce que le faux eBay a reçu, lu par le test après la fin de run.
type seenRequest struct {
	mu      sync.Mutex
	token   *http.Request
	form    url.Values
	user    string
	pass    string
	basicOK bool
	search  []*http.Request
}

func TestSearchSendsTokenRequestAndFilters(t *testing.T) {
	cases := []struct {
		criteria, shipTo, filter string
	}{
		{`{"query":"12TB NAS"}`, "FR", "deliveryCountry:FR,conditionIds:{1000|1500|1750|2000|2010|2020|2030|2500|2750|3000|4000|5000|6000}"},
		{`{"query":"12TB NAS","ship_to":"DE"}`, "DE", "deliveryCountry:DE,conditionIds:{1000|1500|1750|2000|2010|2020|2030|2500|2750|3000|4000|5000|6000}"},
		{`{"query":"12TB NAS","conditions":["new","used"]}`, "FR", "deliveryCountry:FR,conditionIds:{1000|1500|1750|2750|3000|4000|5000|6000}"},
		{`{"query":"12TB NAS","conditions":["refurbished"]}`, "FR", "deliveryCountry:FR,conditionIds:{2000|2010|2020|2030|2500}"},
		{`{"query":"12TB NAS","max_price":{"amount":18990,"currency":"EUR"}}`, "FR", "deliveryCountry:FR,conditionIds:{1000|1500|1750|2000|2010|2020|2030|2500|2750|3000|4000|5000|6000},price:[..189.90],priceCurrency:EUR"},
		{`{"query":"12TB NAS","max_price":{"amount":5,"currency":"EUR"}}`, "FR", "deliveryCountry:FR,conditionIds:{1000|1500|1750|2000|2010|2020|2030|2500|2750|3000|4000|5000|6000},price:[..0.05],priceCurrency:EUR"},
	}
	for _, c := range cases {
		t.Run(c.criteria, func(t *testing.T) {
			var seen seenRequest
			token := serveFile(t, "token.json", http.StatusOK)
			search := serveFile(t, "search.json", http.StatusOK)
			f := newFake(t, map[string]http.HandlerFunc{
				"/token": func(w http.ResponseWriter, r *http.Request) {
					seen.mu.Lock()
					_ = r.ParseForm()
					seen.token, seen.form = r, r.PostForm
					seen.user, seen.pass, seen.basicOK = r.BasicAuth()
					seen.mu.Unlock()
					token(w, r)
				},
				"/item_summary/search": func(w http.ResponseWriter, r *http.Request) {
					seen.mu.Lock()
					seen.search = append(seen.search, r)
					seen.mu.Unlock()
					search(w, r)
				},
			})
			if code, _, errOut := call(t, f.cfg, "search", c.criteria); code != contract.ExitOK {
				t.Fatalf("code %d, stderr %q", code, errOut)
			}
			seen.mu.Lock()
			defer seen.mu.Unlock()

			tok := seen.token
			if tok == nil {
				t.Fatal("aucune demande de jeton")
			}
			if tok.Method != http.MethodPost || !strings.HasPrefix(tok.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
				t.Errorf("jeton : %s %s", tok.Method, tok.Header.Get("Content-Type"))
			}
			if !seen.basicOK || seen.user != testClientID || seen.pass != testClientSecret {
				t.Error("jeton : identifiants absents ou faux dans l'en-tête Basic")
			}
			if seen.form.Get("grant_type") != "client_credentials" || seen.form.Get("scope") != "https://api.ebay.com/oauth/api_scope" {
				t.Errorf("jeton : formulaire %v", seen.form)
			}

			if len(seen.search) != 1 {
				t.Fatalf("%d appels de recherche, attendu 1", len(seen.search))
			}
			r := seen.search[0]
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+testToken {
				t.Error("recherche : méthode ou jeton Bearer faux")
			}
			for h, want := range map[string]string{
				"X-EBAY-C-MARKETPLACE-ID": "EBAY_FR",
				"Accept-Language":         "fr-FR",
				"X-EBAY-C-ENDUSERCTX":     "contextualLocation=country%3D" + c.shipTo,
			} {
				if got := r.Header.Get(h); got != want {
					t.Errorf("en-tête %s = %q, attendu %q", h, got, want)
				}
			}
			q := r.URL.Query()
			for k, want := range map[string]string{"q": "12TB NAS", "limit": "200", "offset": "0", "filter": c.filter} {
				if got := q.Get(k); got != want {
					t.Errorf("paramètre %s = %q, attendu %q", k, got, want)
				}
			}
			if q.Has("sort") {
				t.Errorf("tri demandé : %q", q.Get("sort"))
			}
		})
	}
}

func TestSearchWritesOnlyValidListings(t *testing.T) {
	f := searchFixture(t)
	ids, out, _ := searchIDs(t, f.cfg, `{"query":"12TB NAS"}`)
	want := []string{"v1|110000000001|0", "v1|110000000002|0", "v1|110000000003|0", "v1|110000000004|0", "v1|110000000005|0", "v1|110000000010|0"}
	if !slices.Equal(ids, want) {
		t.Errorf("ids %v, attendu %v", ids, want)
	}
	if strings.Contains(out, "seller") || strings.Contains(out, "vendeur-exemple") {
		t.Errorf("le vendeur est émis : %s", out)
	}
	if strings.Contains(out, `<`) || strings.Contains(out, `&`) {
		t.Errorf("échappement HTML dans la sortie : %s", out)
	}
}

// skipLine rend la ligne de stderr qui écarte id, ou "".
func skipLine(stderr, id string) string {
	for _, line := range strings.Split(stderr, "\n") {
		if strings.Contains(line, id) {
			return line
		}
	}
	return ""
}

func TestSearchSkipsUnusableItems(t *testing.T) {
	f := searchFixture(t)
	_, _, errOut := searchIDs(t, f.cfg, `{"query":"12TB NAS"}`)
	for id, reason := range map[string]string{
		"v1|110000000006|0": "variants",
		"v1|110000000007|0": "amount",
		"v1|110000000008|0": "text",
		"v1|110000000009|0": "condition",
	} {
		if line := skipLine(errOut, id); !strings.Contains(line, reason) {
			t.Errorf("%s : ligne %q ne dit pas %s", id, line, reason)
		}
	}
	for _, total := range []string{"variants 1", "amount 1", "text 1", "condition 1"} {
		if !strings.Contains(errOut, total) {
			t.Errorf("stderr %q sans le total %q", errOut, total)
		}
	}

	// Le même article revient à la page suivante : il n'est écrit qu'une fois.
	f = duplicatePages(t)
	ids, _, errOut := searchIDs(t, f.cfg, `{"query":"12TB NAS"}`)
	if !slices.Equal(ids, []string{"v1|110000000001|0"}) {
		t.Errorf("ids %v, attendu un seul v1|110000000001|0", ids)
	}
	if f.count("/item_summary/search") != 2 || !strings.Contains(errOut, "duplicate 1") {
		t.Errorf("%d pages, stderr %q ; attendu 2 pages et un doublon", f.count("/item_summary/search"), errOut)
	}
}

// duplicatePages serves the same item on two pages: the first page links to the second.
func duplicatePages(t *testing.T) *fake {
	t.Helper()
	page := func(offset int, next bool) string {
		body := fmt.Sprintf(`{"total":2,"offset":%d,"itemSummaries":[{"itemId":"v1|110000000001|0","title":"Disque dur NAS 12 To","itemWebUrl":"https://www.ebay.fr/itm/110000000001","price":{"value":"189.90","currency":"EUR"},"conditionId":"1000"}]`, offset)
		if next {
			body += `,"next":"https://api.ebay.com/buy/browse/v1/item_summary/search?offset=200"`
		}
		return body + "}"
	}
	return newFake(t, map[string]http.HandlerFunc{
		"/token": serveFile(t, "token.json", http.StatusOK),
		"/item_summary/search": func(w http.ResponseWriter, r *http.Request) {
			offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
			_, _ = w.Write([]byte(page(offset, offset == 0)))
		},
	})
}

// generated sert des pages fabriquées selon offset et limit, sur 10 000 articles. usable à
// false rend des articles à variantes, tous écartés.
func generated(t *testing.T, usable bool) *fake {
	t.Helper()
	return newFake(t, map[string]http.HandlerFunc{
		"/token": serveFile(t, "token.json", http.StatusOK),
		"/item_summary/search": func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			offset, _ := strconv.Atoi(q.Get("offset"))
			limit, _ := strconv.Atoi(q.Get("limit"))
			type item struct {
				ItemID        string     `json:"itemId"`
				Title         string     `json:"title"`
				ItemWebURL    string     `json:"itemWebUrl"`
				Price         ebayAmount `json:"price"`
				ConditionID   string     `json:"conditionId"`
				ItemGroupType string     `json:"itemGroupType,omitempty"`
			}
			resp := struct {
				Total  int    `json:"total"`
				Offset int    `json:"offset"`
				Next   string `json:"next,omitempty"`
				Items  []item `json:"itemSummaries"`
			}{Total: 10000, Offset: offset, Next: "https://api.ebay.com/buy/browse/v1/item_summary/search?offset=" + strconv.Itoa(offset+limit)}
			for i := offset; i < offset+limit; i++ {
				it := item{
					ItemID:      fmt.Sprintf("v1|2%011d|0", i),
					Title:       fmt.Sprintf("Disque dur NAS exemple %d", i),
					ItemWebURL:  fmt.Sprintf("https://www.ebay.fr/itm/2%011d", i),
					Price:       ebayAmount{Value: "100.00", Currency: "EUR"},
					ConditionID: "3000",
				}
				if !usable {
					it.ItemGroupType = "SELLER_DEFINED_VARIATIONS"
				}
				resp.Items = append(resp.Items, it)
			}
			_ = json.NewEncoder(w).Encode(resp)
		},
	})
}

func TestSearchPaginatesToLimit(t *testing.T) {
	cases := []struct {
		criteria string
		lines    int
		calls    int
	}{
		{`{"query":"12TB NAS","limit":250}`, 250, 2},
		{`{"query":"12TB NAS","limit":3}`, 3, 1},
		{`{"query":"12TB NAS"}`, 200, 1},
		{`{"query":"12TB NAS","limit":1000}`, 1000, 5},
	}
	for _, c := range cases {
		f := generated(t, true)
		ids, _, _ := searchIDs(t, f.cfg, c.criteria)
		if len(ids) != c.lines || f.count("/item_summary/search") != c.calls {
			t.Errorf("%s : %d lignes en %d appels, attendu %d en %d", c.criteria, len(ids), f.count("/item_summary/search"), c.lines, c.calls)
		}
		// Les ids gardés sont les premiers, dans l'ordre d'eBay.
		for i, id := range ids {
			if want := fmt.Sprintf("v1|2%011d|0", i); id != want {
				t.Fatalf("%s : ligne %d id %s, attendu %s", c.criteria, i, id, want)
			}
		}
	}

	// limit 250 : la seconde page commence à l'offset 200.
	var mu sync.Mutex
	var offsets []string
	f := generated(t, true)
	inner := f.cfg.client.Transport
	f.cfg.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/item_summary/search" {
			mu.Lock()
			offsets = append(offsets, r.URL.Query().Get("offset"))
			mu.Unlock()
		}
		return inner.RoundTrip(r)
	})
	searchIDs(t, f.cfg, `{"query":"12TB NAS","limit":250}`)
	if !slices.Equal(offsets, []string{"0", "200"}) {
		t.Errorf("offsets %v, attendu [0 200]", offsets)
	}

	// Tout est écarté : une page de plus que limit / 200, pas davantage.
	for criteria, calls := range map[string]int{`{"query":"12TB NAS"}`: 2, `{"query":"12TB NAS","limit":250}`: 3} {
		f = generated(t, false)
		if ids, _, _ := searchIDs(t, f.cfg, criteria); len(ids) != 0 || f.count("/item_summary/search") != calls {
			t.Errorf("%s tout écarté : %d lignes en %d appels, attendu 0 en %d", criteria, len(ids), f.count("/item_summary/search"), calls)
		}
	}

	// Sans next, une seule page même si limit n'est pas atteinte.
	f = searchFixture(t)
	searchIDs(t, f.cfg, `{"query":"12TB NAS","limit":1000}`)
	if n := f.count("/item_summary/search"); n != 1 {
		t.Errorf("sans next : %d appels, attendu 1", n)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// blocked bloque jusqu'à la fin du test ou l'abandon de la demande. Le corps est lu d'abord :
// sans cela, le serveur ne voit pas le client raccrocher et Close attendrait la fin du test.
func blocked(t *testing.T) http.HandlerFunc {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	return func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}
}

// padded rend un JSON valide de recherche vide, complété d'espaces jusqu'à size octets.
func padded(size int) []byte {
	body := []byte(`{"total":0,"itemSummaries":[]}`)
	return append(body, bytes.Repeat([]byte(" "), size-len(body))...)
}

// failure est un cas d'échec de la recherche : le faux eBay, le code attendu et une vérification
// de plus sur le faux une fois run fini.
type failure struct {
	name    string
	routes  func(t *testing.T) map[string]http.HandlerFunc
	code    int
	message string
	check   func(t *testing.T, f *fake)
}

func failures() []failure {
	withToken := func(search func(t *testing.T) http.HandlerFunc) func(t *testing.T) map[string]http.HandlerFunc {
		return func(t *testing.T) map[string]http.HandlerFunc {
			return map[string]http.HandlerFunc{
				"/token":               serveFile(t, "token.json", http.StatusOK),
				"/item_summary/search": search(t),
				"/item/": func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusTeapot)
				},
			}
		}
	}
	tokenOnly := func(name string, status int) func(t *testing.T) map[string]http.HandlerFunc {
		return func(t *testing.T) map[string]http.HandlerFunc {
			return map[string]http.HandlerFunc{
				"/token":               serveFile(t, name, status),
				"/item_summary/search": serveFile(t, "search.json", http.StatusOK),
			}
		}
	}
	noSearch := func(t *testing.T, f *fake) {
		if n := f.count("/item_summary/search"); n != 0 {
			t.Errorf("%d recherches après un refus du jeton", n)
		}
	}
	return []failure{
		{"jeton refusé 401", tokenOnly("token_invalid_client.json", http.StatusUnauthorized), contract.ExitNotConfigured, "credentials", noSearch},
		{"jeton refusé 400", tokenOnly("token_invalid_client.json", http.StatusBadRequest), contract.ExitNotConfigured, "credentials", noSearch},
		{"jeton 500", tokenOnly("error_500.json", http.StatusInternalServerError), contract.ExitError, "500", noSearch},
		{"token 429", tokenOnly("error_429.json", http.StatusTooManyRequests), contract.ExitRateLimited, "429", func(t *testing.T, f *fake) {
			noSearch(t, f)
			if n := f.count("/token"); n != 1 {
				t.Errorf("%d token requests after a 429, expected 1 with no retry", n)
			}
		}},
		{"token without access_token", func(t *testing.T) map[string]http.HandlerFunc {
			return map[string]http.HandlerFunc{
				"/token": func(w http.ResponseWriter, _ *http.Request) {
					_, _ = w.Write([]byte(`{"expires_in":7200,"token_type":"Application Access Token"}`))
				},
				"/item_summary/search": serveFile(t, "search.json", http.StatusOK),
			}
		}, contract.ExitError, "access_token", noSearch},
		{"token 302", func(t *testing.T) map[string]http.HandlerFunc {
			return map[string]http.HandlerFunc{
				"/token": func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, "/item_summary/search", http.StatusFound)
				},
				"/item_summary/search": serveFile(t, "search.json", http.StatusOK),
			}
		}, contract.ExitError, "302", noSearch},
		{"recherche 429", withToken(func(t *testing.T) http.HandlerFunc {
			return serveFile(t, "error_429.json", http.StatusTooManyRequests)
		}), contract.ExitRateLimited, "429", func(t *testing.T, f *fake) {
			if n := f.count("/item_summary/search"); n != 1 {
				t.Errorf("%d appels après un 429, attendu 1 sans nouvelle tentative", n)
			}
		}},
		{"recherche 500", withToken(func(t *testing.T) http.HandlerFunc {
			return serveFile(t, "error_500.json", http.StatusInternalServerError)
		}), contract.ExitError, "12000", nil},
		{"redirection", withToken(func(*testing.T) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/item/v1|1|0", http.StatusFound)
			}
		}), contract.ExitError, "302", func(t *testing.T, f *fake) {
			if n := f.count("/item/"); n != 0 {
				t.Errorf("redirection suivie : %d appels sur la cible", n)
			}
		}},
		{"corps de 4 Mio plus 1 octet", withToken(func(*testing.T) http.HandlerFunc {
			body := padded(maxBody + 1)
			return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }
		}), contract.ExitError, "4 MiB", nil},
		{"corps sans fin", withToken(func(*testing.T) http.HandlerFunc {
			return func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"total":0,"itemSummaries":[]}`))
				chunk := bytes.Repeat([]byte(" "), 64<<10)
				for {
					if _, err := w.Write(chunk); err != nil {
						return
					}
				}
			}
		}), contract.ExitError, "4 MiB", nil},
		{"serveur bloqué", withToken(blocked), contract.ExitError, "timeout", nil},
		{"jeton bloqué", func(t *testing.T) map[string]http.HandlerFunc {
			return map[string]http.HandlerFunc{"/token": blocked(t)}
		}, contract.ExitError, "timeout", noSearch},
	}
}

func TestSearchErrorsMapToExitCodes(t *testing.T) {
	for _, c := range failures() {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t, c.routes(t))
			start := time.Now()
			code, out, errOut := call(t, f.cfg, "search", `{"query":"12TB NAS"}`)
			if elapsed := time.Since(start); elapsed > 4*time.Second {
				t.Errorf("fini en %v, attendu moins de 4 s", elapsed)
			}
			if code != c.code || out != "" {
				t.Errorf("code %d, stdout %q ; attendu %d et rien", code, out, c.code)
			}
			if !strings.Contains(errOut, c.message) {
				t.Errorf("stderr %q ne contient pas %q", errOut, c.message)
			}
			if c.check != nil {
				c.check(t, f)
			}
		})
	}

	// Un corps de 4 Mio pile reste lu.
	body := padded(maxBody)
	f := newFake(t, map[string]http.HandlerFunc{
		"/token":               serveFile(t, "token.json", http.StatusOK),
		"/item_summary/search": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) },
	})
	if code, _, errOut := call(t, f.cfg, "search", `{"query":"12TB NAS"}`); code != contract.ExitOK {
		t.Errorf("corps de 4 Mio : code %d, stderr %q", code, errOut)
	}
}

func TestStderrNeverHoldsSecrets(t *testing.T) {
	secrets := []string{testClientSecret, testClientID, testToken, "Basic ", "Bearer "}
	for _, c := range failures() {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t, c.routes(t))
			_, _, errOut := call(t, f.cfg, "search", `{"query":"12TB NAS"}`)
			if errOut == "" {
				t.Fatal("stderr vide sur un échec")
			}
			for _, s := range secrets {
				if strings.Contains(errOut, s) {
					t.Errorf("stderr contient %q : %q", s, errOut)
				}
			}
		})
	}
}

// ebayError sert un corps d'erreur eBay en 500 sur la recherche, après un jeton accordé.
func ebayError(t *testing.T, body []byte) *fake {
	t.Helper()
	return newFake(t, map[string]http.HandlerFunc{
		"/token": serveFile(t, "token.json", http.StatusOK),
		"/item_summary/search": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write(body)
		},
	})
}

func TestEbayErrorMessageIsCutAt200Characters(t *testing.T) {
	body, err := json.Marshal(map[string]any{"errors": []map[string]any{
		{"errorId": 12001, "message": strings.Repeat("ø", 300)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	f := ebayError(t, body)
	code, _, errOut := call(t, f.cfg, "search", `{"query":"12TB NAS"}`)
	if code != contract.ExitError {
		t.Errorf("code %d, attendu %d", code, contract.ExitError)
	}
	for _, want := range []string{"500", "12001", strings.Repeat("ø", 200) + "…"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr %q ne contient pas %q", errOut, want)
		}
	}
	if strings.Contains(errOut, strings.Repeat("ø", 201)) {
		t.Errorf("message de plus de 200 caractères sur stderr : %q", errOut)
	}
}

func TestEbayErrorNeverQuotesTheWholeBody(t *testing.T) {
	const marker = "MARQUEUR-HORS-MESSAGE"
	structured, err := json.Marshal(map[string]any{"errors": []map[string]any{
		{"errorId": 12002, "domain": marker, "category": marker, "longMessage": marker, "message": "panne"},
		{"errorId": 12003, "message": marker},
	}})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		body []byte
		want string
	}{
		{"liste errors", structured, "12002"},
		{"page HTML", []byte("<html><body>" + marker + "</body></html>"), "500"},
		{"JSON sans errors", []byte(`{"detail":"` + marker + `"}`), "500"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := ebayError(t, c.body)
			code, _, errOut := call(t, f.cfg, "search", `{"query":"12TB NAS"}`)
			if code != contract.ExitError || !strings.Contains(errOut, c.want) {
				t.Errorf("code %d, stderr %q ; attendu %d et %q", code, errOut, contract.ExitError, c.want)
			}
			if strings.Contains(errOut, marker) {
				t.Errorf("stderr cite le corps hors du premier message : %q", errOut)
			}
		})
	}
}

// notEnglish finds what an English message never holds: a narrow no-break space, French
// quotation marks or a letter outside ASCII. It returns -1 when there is none.
func notEnglish(s string) rune {
	for _, r := range s {
		if r == '\u202f' || r == '«' || r == '»' || (r > unicode.MaxASCII && unicode.IsLetter(r)) {
			return r
		}
	}
	return -1
}

// contractMessages lists what the contract package says about the values these tests refuse:
// the criteria of badInputs and the fixture items it rejects. The connector quotes them as they
// are; their wording belongs to the contract and its own tests.
func contractMessages(t *testing.T) []string {
	t.Helper()
	var msgs []string
	for _, c := range badInputs() {
		var crit contract.Criteria
		if json.Unmarshal([]byte(c.input), &crit) == nil {
			if err := crit.Validate(); err != nil {
				msgs = append(msgs, err.Error())
			}
		}
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "search.json"))
	if err != nil {
		t.Fatal(err)
	}
	var page searchPage
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	items := page.ItemSummaries
	for _, change := range []func(map[string]any){invisibleTitle} {
		var it ebayItem
		if err := json.Unmarshal(changedItemJSON(t, change), &it); err != nil {
			t.Fatal(err)
		}
		items = append(items, it)
	}
	for _, it := range items {
		var se *skipError
		if _, err := toListing(it); errors.As(err, &se) && se.reason == "text" {
			msgs = append(msgs, se.err.Error())
		}
	}
	return msgs
}

func TestStderrIsEnglish(t *testing.T) {
	quoted := contractMessages(t)
	check := func(t *testing.T, errOut string) {
		t.Helper()
		if errOut == "" {
			t.Fatal("empty stderr")
		}
		own := errOut
		for _, q := range quoted {
			own = strings.ReplaceAll(own, q, "")
		}
		if r := notEnglish(own); r != -1 {
			t.Errorf("stderr holds %q (%U), not English: %q", r, r, errOut)
		}
	}
	for _, c := range failures() {
		t.Run("search "+c.name, func(t *testing.T) {
			f := newFake(t, c.routes(t))
			_, _, errOut := call(t, f.cfg, "search", `{"query":"12TB NAS"}`)
			check(t, errOut)
		})
	}
	for _, c := range badInputs() {
		t.Run("bad input "+c.name, func(t *testing.T) {
			_, _, errOut := call(t, searchFixture(t).cfg, c.op, c.input)
			check(t, errOut)
		})
	}
	for _, c := range getFailures() {
		t.Run("get "+c.name, func(t *testing.T) {
			f := newFake(t, c.routes(t))
			_, _, errOut := call(t, f.cfg, "get", getInput)
			check(t, errOut)
		})
	}
	for _, c := range getBadInputs() {
		t.Run("get bad input "+c.name, func(t *testing.T) {
			_, _, errOut := call(t, itemFixture(t, serveFile(t, "item.json", http.StatusOK)).cfg, "get", c.input)
			check(t, errOut)
		})
	}
	t.Run("get id outside the eBay form", func(t *testing.T) {
		_, _, errOut := call(t, itemFixture(t, serveFile(t, "item.json", http.StatusOK)).cfg, "get", `{"id":"v1|abc|0"}`)
		check(t, errOut)
	})
	t.Run("get 404", func(t *testing.T) {
		_, _, errOut := call(t, itemFixture(t, serveFile(t, "error_404.json", http.StatusNotFound)).cfg, "get", getInput)
		check(t, errOut)
	})
	t.Run("no argument", func(t *testing.T) {
		var out, errOut bytes.Buffer
		run(context.Background(), nil, strings.NewReader(""), &out, &errOut, searchFixture(t).cfg)
		check(t, errOut.String())
	})
	for _, env := range []map[string]string{{}, {envClientID: testClientID}} {
		t.Run(fmt.Sprintf("%d of 2 variables set", len(env)), func(t *testing.T) {
			f := searchFixture(t)
			f.cfg.getenv = func(k string) string { return env[k] }
			_, _, errOut := call(t, f.cfg, "search", `{"query":"12TB NAS"}`)
			check(t, errOut)
		})
	}
	t.Run("skipped listings", func(t *testing.T) {
		_, _, errOut := searchIDs(t, searchFixture(t).cfg, `{"query":"12TB NAS"}`)
		check(t, errOut)
	})
	t.Run("duplicate listing", func(t *testing.T) {
		_, _, errOut := searchIDs(t, duplicatePages(t).cfg, `{"query":"12TB NAS"}`)
		check(t, errOut)
	})
}

// An invisible space is written \u202f, \u00a0 or \u200b in the code: written as is, it cannot
// be told from a plain space when the code is read back.
func TestSourceSpellsInvisibleSpacesAsEscapes(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no Go files found: %v", err)
	}
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.ContainsAny(line, "\u202f\u00a0\u200b") {
				t.Errorf("%s:%d: invisible space written as is, expected its escape", name, i+1)
			}
		}
	}
}

// badInput is a request the connector refuses with code 2 before any call.
type badInput struct {
	name, op, input, message string
}

func badInputs() []badInput {
	oversize := `{"query":"12TB NAS"}` + strings.Repeat(" ", maxInput+1-len(`{"query":"12TB NAS"}`))
	return []badInput{
		{"unknown operation", "delete", `{"query":"12TB NAS"}`, `unknown operation "delete", expected describe|search|get`},
		{"stdin not JSON", "search", `not json`, "unreadable JSON"},
		{"input of 1 MiB plus 1 byte", "search", oversize, "bytes"},
		{"empty query", "search", `{"query":""}`, "query"},
		{"missing query", "search", `{"limit":5}`, "query"},
		{"query of spaces", "search", `{"query":"   "}`, "query"},
		{"limit 1001", "search", `{"query":"12TB NAS","limit":1001}`, "limit"},
		{"max_price in USD", "search", `{"query":"12TB NAS","max_price":{"amount":20000,"currency":"USD"}}`, "max_price"},
	}
}

func TestBadInputExitsTwo(t *testing.T) {
	check := func(t *testing.T, f *fake, code int, out, errOut, message string) {
		t.Helper()
		if code != contract.ExitBadInput || out != "" {
			t.Errorf("code %d, stdout %q; expected %d and nothing", code, out, contract.ExitBadInput)
		}
		if !strings.Contains(errOut, message) {
			t.Errorf("stderr %q does not hold %q", errOut, message)
		}
		for _, p := range paths {
			if n := f.count(p); n != 0 {
				t.Errorf("%d calls to %s for a refused request", n, p)
			}
		}
	}
	for _, c := range badInputs() {
		t.Run(c.name, func(t *testing.T) {
			f := searchFixture(t)
			code, out, errOut := call(t, f.cfg, c.op, c.input)
			check(t, f, code, out, errOut, c.message)
		})
	}
	t.Run("no argument", func(t *testing.T) {
		f := searchFixture(t)
		var out, errOut bytes.Buffer
		code := run(context.Background(), nil, strings.NewReader(""), &out, &errOut, f.cfg)
		check(t, f, code, out.String(), errOut.String(), "usage: ebay describe|search|get")
	})
}

func TestDefaultConfigTargetsEbayOverHTTPS(t *testing.T) {
	cfg := defaultConfig()
	if cfg.tokenURL != "https://api.ebay.com/identity/v1/oauth2/token" || cfg.apiURL != "https://api.ebay.com/buy/browse/v1" {
		t.Errorf("adresses %s et %s", cfg.tokenURL, cfg.apiURL)
	}
	if cfg.searchTimeout != 50*time.Second || cfg.getTimeout != 15*time.Second {
		t.Errorf("délais %v et %v, attendu 50 s et 15 s", cfg.searchTimeout, cfg.getTimeout)
	}
	if cfg.client == nil || cfg.client.CheckRedirect == nil {
		t.Fatal("client sans refus de redirection")
	}
	req := httptest.NewRequest(http.MethodGet, "https://ailleurs.example/", nil)
	if err := cfg.client.CheckRedirect(req, nil); err != http.ErrUseLastResponse {
		t.Errorf("redirection : %v, attendu http.ErrUseLastResponse", err)
	}
}
