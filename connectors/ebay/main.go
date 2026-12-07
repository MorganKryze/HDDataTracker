// Command ebay is the eBay France connector: it searches listings through the official Browse
// API on EBAY_FR and writes them in the v1 contract format.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/MorganKryze/HDDataTracker/contract"
)

const (
	name    = "ebay"
	version = "0.1.0"
	shop    = "eBay France"
)

const (
	envClientID     = "EBAY_CLIENT_ID"
	envClientSecret = "EBAY_CLIENT_SECRET"
)

const (
	marketplace = "EBAY_FR"
	// pageSize is the largest page of a Browse search.
	pageSize     = 200
	defaultLimit = 200
)

const (
	// maxInput caps what is read from stdin: criteria fit in a few hundred bytes.
	maxInput = 1 << 20
	// maxBody caps each eBay response read: a page of 200 items is a few hundred KiB.
	maxBody = 4 << 20
)

var (
	errBadInput      = errors.New("bad request")
	errNotConfigured = errors.New("connector not configured")
	errRateLimited   = errors.New("eBay is limiting calls (429), try again later")
	errNotFound      = errors.New("listing not found")
)

// maxSkipLines caps the skipped-listing lines on stderr; the total per reason follows.
const maxSkipLines = 20

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr, defaultConfig()))
}

// run performs the operation args[0] and returns the contract exit code. Errors go to stderr,
// never with the value of an environment variable or the token.
func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, cfg config) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, "usage: %s describe|search|get\n", name)
		return contract.ExitBadInput
	}
	var err error
	switch args[0] {
	case "describe":
		err = describe(stdout)
	case "search":
		if cfg, err = buildEndpoints(cfg); err == nil {
			err = search(ctx, stdin, stdout, stderr, cfg)
		}
	case "get":
		if cfg, err = buildEndpoints(cfg); err == nil {
			err = get(ctx, stdin, stdout, cfg)
		}
	default:
		err = fmt.Errorf("%w: unknown operation %q, expected describe|search|get", errBadInput, args[0])
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
	}
	return exitCode(err)
}

// exitCode maps an error to a contract exit code.
func exitCode(err error) int {
	switch {
	case err == nil:
		return contract.ExitOK
	case errors.Is(err, errBadInput):
		return contract.ExitBadInput
	case errors.Is(err, errNotFound):
		return contract.ExitNotFound
	case errors.Is(err, errRateLimited):
		return contract.ExitRateLimited
	case errors.Is(err, errNotConfigured):
		return contract.ExitNotConfigured
	}
	return contract.ExitError
}

// describe reads no variable: the core calls it before any configuration.
func describe(stdout io.Writer) error {
	return newEncoder(stdout).Encode(contract.Description{
		Contract: contract.Version,
		Name:     name,
		Version:  version,
		Shop:     shop,
		Criteria: []string{"query", "conditions", "max_price", "ship_to", "limit"},
		Env:      buildEnv,
		// Default Browse quota of an eBay account.
		Limits: contract.Limits{RequestsPerDay: 5000, MaxResults: contract.MaxLimit},
	})
}

// searchPage is a page of a Browse search.
type searchPage struct {
	Next          string     `json:"next"`
	ItemSummaries []ebayItem `json:"itemSummaries"`
}

func search(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, cfg config) error {
	var c contract.Criteria
	if err := readJSON(stdin, &c); err != nil {
		return err
	}
	if err := c.Validate(); err != nil {
		return fmt.Errorf("%w: %v", errBadInput, err)
	}
	q, err := searchParams(c)
	if err != nil {
		return err
	}
	limit := c.Limit
	if limit == 0 {
		limit = defaultLimit
	}

	ctx, cancel := context.WithTimeout(ctx, cfg.searchTimeout)
	defer cancel()
	s, err := newSession(ctx, cfg)
	if err != nil {
		return err
	}

	enc := newEncoder(stdout)
	skipped := newSkipLog(stderr)
	defer skipped.total()
	written := map[string]bool{}
	// One page more than needed makes up for skipped items without letting calls run on.
	maxPages := (limit+pageSize-1)/pageSize + 1
	for page := 0; page < maxPages && len(written) < limit; page++ {
		q.Set("offset", strconv.Itoa(page*pageSize))
		var p searchPage
		if err := s.getJSON(ctx, "/item_summary/search", q, shipTo(c), &p); err != nil {
			return fmt.Errorf("eBay search: %w", err)
		}
		for _, it := range p.ItemSummaries {
			if len(written) == limit {
				break
			}
			l, err := toListing(it)
			if err != nil {
				skipped.add(it.ItemID, err)
				continue
			}
			if written[l.ID] {
				skipped.add(l.ID, &skipError{reason: "duplicate", err: errors.New("id already written")})
				continue
			}
			if err := enc.Encode(l); err != nil {
				return fmt.Errorf("writing to stdout: %w", err)
			}
			written[l.ID] = true
		}
		if p.Next == "" || len(p.ItemSummaries) == 0 {
			break
		}
	}
	return nil
}

// skipLog writes the first skipped items to stderr, then a total per reason.
type skipLog struct {
	w      io.Writer
	lines  int
	counts map[string]int
}

func newSkipLog(w io.Writer) *skipLog { return &skipLog{w: w, counts: map[string]int{}} }

func (s *skipLog) add(id string, err error) {
	reason := "text"
	var se *skipError
	if errors.As(err, &se) {
		reason = se.reason
	}
	s.counts[reason]++
	if s.lines < maxSkipLines {
		s.lines++
		fmt.Fprintf(s.w, "%s: listing %q skipped (%s): %v\n", name, id, reason, err)
	}
}

func (s *skipLog) total() {
	var parts []string
	for _, r := range skipReasons {
		if n := s.counts[r]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", r, n))
		}
	}
	if len(parts) > 0 {
		fmt.Fprintf(s.w, "%s: listings skipped: %s\n", name, strings.Join(parts, ", "))
	}
}

// readJSON reads one JSON object from stdin. Unknown keys are ignored, as the contract requires;
// unreadable input is a bad request.
func readJSON(stdin io.Reader, v any) error {
	raw, err := io.ReadAll(io.LimitReader(stdin, maxInput+1))
	if err != nil {
		return fmt.Errorf("reading stdin: %w", err)
	}
	if len(raw) > maxInput {
		return fmt.Errorf("%w: input over %d bytes", errBadInput, maxInput)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%w: unreadable JSON on stdin (%v)", errBadInput, err)
	}
	return nil
}

// newEncoder writes one value per line without escaping < > &: titles stay readable and the core
// escapes them when it displays them.
func newEncoder(w io.Writer) *json.Encoder {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc
}
