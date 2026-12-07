// Commande fakeebay est un faux eBay local pour essayer le connecteur sans clé. Il sert le jeton,
// la recherche et la lecture par id de l'API Browse sur une vingtaine d'annonces de disques NAS,
// sur 127.0.0.1 seulement.
//
// Sans argument, il écrit son adresse sur stdout et sert jusqu'à Ctrl-C. Avec une commande, il
// la lance avec EBAY_DEMO_BASE_URL à son adresse, s'arrête quand elle se termine et sort avec
// son code.
package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// envBaseURL est la variable que lit le connecteur construit avec le tag ebaydemo.
const envBaseURL = "EBAY_DEMO_BASE_URL"

// fakeToken est le seul jeton que le faux eBay délivre et accepte.
const fakeToken = "jeton-de-demonstration"

// items sont les annonces servies, au format d'une lecture par id de l'API Browse.
//
//go:embed items.json
var items []byte

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	ln, err := listen()
	if err != nil {
		fmt.Fprintf(stderr, "fakeebay : écoute impossible sur 127.0.0.1 : %v\n", err)
		return 1
	}
	srv := &http.Server{Handler: newHandler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	base := "http://" + ln.Addr().String()

	if len(args) == 0 {
		fmt.Fprintln(stdout, base)
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
		return 0
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append(os.Environ(), envBaseURL+"="+base)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
	err = cmd.Run()
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		return ee.ExitCode()
	case err != nil:
		fmt.Fprintf(stderr, "fakeebay : lancement de %s impossible : %v\n", args[0], err)
		return 1
	}
	return 0
}

// listen opens a free port on 127.0.0.1: the fake eBay is never reachable from another machine.
func listen() (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:0")
}

// server rejoue les réponses de l'API Browse sur les annonces de items.json.
type server struct {
	items []map[string]any
	byID  map[string]map[string]any
}

// summaryOnly sont les champs d'une lecture par id absents d'un résultat de recherche.
var summaryOnly = []string{"brand", "mpn", "estimatedAvailabilities"}

func newHandler() http.Handler {
	s := &server{byID: map[string]map[string]any{}}
	if err := json.Unmarshal(items, &s.items); err != nil {
		panic(fmt.Sprintf("items.json illisible : %v", err))
	}
	for _, it := range s.items {
		s.byID[it["itemId"].(string)] = it
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /identity/v1/oauth2/token", s.token)
	mux.HandleFunc("GET /buy/browse/v1/item_summary/search", s.authorized(s.search))
	mux.HandleFunc("GET /buy/browse/v1/item/{id}", s.authorized(s.item))
	return mux
}

// token délivre un jeton pour tout identifiant et secret non vides, comme eBay pour une clé
// valide. Ils ne sont ni gardés ni écrits.
func (s *server) token(w http.ResponseWriter, r *http.Request) {
	id, secret, ok := basicAuth(r)
	if !ok || id == "" || secret == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "invalid_client", "error_description": "client authentication failed",
		})
		return
	}
	if r.PostFormValue("grant_type") != "client_credentials" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "unsupported_grant_type", "error_description": "grant type in request is not supported by the authorization server",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": fakeToken, "expires_in": 7200, "token_type": "Application Access Token",
	})
}

// basicAuth lit l'en-tête Basic. r.BasicAuth refuse un identifiant vide sans le dire : le
// décoder ici distingue « absent » de « vide ».
func basicAuth(r *http.Request) (id, secret string, ok bool) {
	raw, found := strings.CutPrefix(r.Header.Get("Authorization"), "Basic ")
	if !found {
		return "", "", false
	}
	dec, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", "", false
	}
	return strings.Cut(string(dec), ":")
}

func (s *server) authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+fakeToken {
			writeError(w, http.StatusUnauthorized, 1001, "OAuth", "Invalid access token. Check the value of the Authorization HTTP request header.")
			return
		}
		next(w, r)
	}
}

// search rend une page des annonces. Les mots-clés et les filtres ne trient rien : la
// démonstration montre toujours les mêmes annonces.
func (s *server) search(w http.ResponseWriter, r *http.Request) {
	limit, okLimit := intParam(r, "limit", 50)
	offset, okOffset := intParam(r, "offset", 0)
	if !okLimit || !okOffset || limit < 1 || limit > 200 || offset < 0 {
		writeError(w, http.StatusBadRequest, 12001, "API_BROWSE", "The value of limit or offset is invalid.")
		return
	}
	start, end := min(offset, len(s.items)), min(offset+limit, len(s.items))
	summaries := make([]map[string]any, 0, end-start)
	for _, it := range s.items[start:end] {
		sum := make(map[string]any, len(it))
		for k, v := range it {
			sum[k] = v
		}
		for _, k := range summaryOnly {
			delete(sum, k)
		}
		summaries = append(summaries, sum)
	}
	page := map[string]any{
		"href":          pageURL(r, offset, limit),
		"total":         len(s.items),
		"limit":         limit,
		"offset":        offset,
		"itemSummaries": summaries,
	}
	if end < len(s.items) {
		page["next"] = pageURL(r, end, limit)
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *server) item(w http.ResponseWriter, r *http.Request) {
	it, ok := s.byID[r.PathValue("id")]
	if !ok {
		writeError(w, http.StatusNotFound, 11001, "API_BROWSE", "The specified item Id was not found.")
		return
	}
	writeJSON(w, http.StatusOK, it)
}

func intParam(r *http.Request, name string, def int) (int, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil
}

func pageURL(r *http.Request, offset, limit int) string {
	q := r.URL.Query()
	q.Set("offset", strconv.Itoa(offset))
	q.Set("limit", strconv.Itoa(limit))
	return "http://" + r.Host + r.URL.Path + "?" + q.Encode()
}

// writeError écrit une erreur au format de l'API Browse.
func writeError(w http.ResponseWriter, status, errorID int, domain, message string) {
	writeJSON(w, status, map[string]any{"errors": []map[string]any{{
		"errorId": errorID, "domain": domain, "category": "REQUEST", "message": message,
	}}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
