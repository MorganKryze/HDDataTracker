// Command fakeebay is a local fake eBay to try the connector without a key. It serves the token,
// the search and the read by id of the Browse API over twenty NAS drive listings, on 127.0.0.1
// only.
//
// With no argument, it writes its address to stdout and serves until Ctrl-C. With a command, it
// runs it with EBAY_DEMO_BASE_URL set to its address, stops when it ends and exits with its code.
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

// envBaseURL is the variable the connector built with the ebaydemo tag reads.
const envBaseURL = "EBAY_DEMO_BASE_URL"

// fakeToken is the only token the fake eBay grants and accepts.
const fakeToken = "demo-token"

// items are the listings served, in the format of a Browse API read by id.
//
//go:embed items.json
var items []byte

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	ln, err := listen()
	if err != nil {
		fmt.Fprintf(stderr, "fakeebay: cannot listen on 127.0.0.1: %v\n", err)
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
		fmt.Fprintf(stderr, "fakeebay: cannot start %s: %v\n", args[0], err)
		return 1
	}
	return 0
}

// listen opens a free port on 127.0.0.1: the fake eBay is never reachable from another machine.
func listen() (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:0")
}

// server replays Browse API responses over the listings of items.json.
type server struct {
	items []map[string]any
	byID  map[string]map[string]any
}

// summaryOnly are the fields of a read by id that a search result lacks.
var summaryOnly = []string{"brand", "mpn", "estimatedAvailabilities"}

func newHandler() http.Handler {
	s := &server{byID: map[string]map[string]any{}}
	if err := json.Unmarshal(items, &s.items); err != nil {
		panic(fmt.Sprintf("unreadable items.json: %v", err))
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

// token grants a token for any non-empty id and secret, as eBay does for a valid key. They are
// neither kept nor written.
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

// basicAuth reads the Basic header. r.BasicAuth refuses an empty id without saying so: decoding it
// here tells "missing" from "empty".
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

// search returns a page of the listings. Keywords and filters sort nothing: the demo always shows
// the same listings.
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

// writeError writes an error in the Browse API format.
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
