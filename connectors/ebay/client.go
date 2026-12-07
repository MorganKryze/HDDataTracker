package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// config holds what touches the outside world. The eBay addresses are fixed in defaultConfig, and
// in the normal build no environment variable changes them: otherwise the credentials could go
// elsewhere. Tests give other addresses, and so does the demo build (tag ebaydemo), which reads
// EBAY_DEMO_BASE_URL and accepts only http://127.0.0.1:<port> (endpoints_demo.go).
type config struct {
	getenv        func(string) string
	tokenURL      string
	apiURL        string
	client        *http.Client
	searchTimeout time.Duration
	getTimeout    time.Duration
}

// defaultConfig targets the production eBay API. The timeouts stay under the core's (60 s and
// 20 s), so the connector exits with a clear message before the core kills it.
func defaultConfig() config {
	return config{
		getenv:        os.Getenv,
		tokenURL:      "https://api.ebay.com/identity/v1/oauth2/token",
		apiURL:        "https://api.ebay.com/buy/browse/v1",
		client:        newHTTPClient(http.DefaultTransport),
		searchTimeout: 50 * time.Second,
		getTimeout:    15 * time.Second,
	}
}

// newHTTPClient returns a client that follows no redirect: following one would send the
// Authorization header, credentials or token, to an address the code did not choose. A 3xx becomes
// an error response. No Timeout: the operation context bounds all calls together.
func newHTTPClient(rt http.RoundTripper) *http.Client {
	return &http.Client{
		Transport: rt,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// apiError is a non-2xx eBay response. It quotes only the status, the errorId and the cut
// message, never the whole body.
type apiError struct {
	Status, ErrorID int
	Message         string
}

func (e *apiError) Error() string {
	msg := fmt.Sprintf("eBay answers %d", e.Status)
	if e.ErrorID != 0 {
		msg += fmt.Sprintf(" (errorId %d)", e.ErrorID)
	}
	if e.Message != "" {
		msg += fmt.Sprintf(": %q", cutRunes(e.Message, 200))
	}
	return msg
}

func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// newAPIError reads the errors list of an eBay response, if it has one.
func newAPIError(status int, body []byte) *apiError {
	var resp struct {
		Errors []struct {
			ErrorID int    `json:"errorId"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	e := &apiError{Status: status}
	if json.Unmarshal(body, &resp) == nil && len(resp.Errors) > 0 {
		e.ErrorID, e.Message = resp.Errors[0].ErrorID, resp.Errors[0].Message
	}
	return e
}

// session holds the application token of one run. It lives in memory only and is lost on exit:
// never written to disk, to stderr or into an error. One token per run costs a call, and no
// secret stays on the machine.
type session struct {
	cfg   config
	token string
}

// newSession reads the credentials and requests an application token. A missing or empty
// variable stops everything before any call, naming it without showing any value.
func newSession(ctx context.Context, cfg config) (*session, error) {
	id, secret := cfg.getenv(envClientID), cfg.getenv(envClientSecret)
	var missing []string
	if id == "" {
		missing = append(missing, envClientID)
	}
	if secret == "" {
		missing = append(missing, envClientSecret)
	}
	switch len(missing) {
	case 1:
		return nil, fmt.Errorf("%w: variable %s missing or empty", errNotConfigured, missing[0])
	case 2:
		return nil, fmt.Errorf("%w: variables %s missing or empty", errNotConfigured, strings.Join(missing, " and "))
	}

	form := url.Values{
		"grant_type": {"client_credentials"},
		"scope":      {"https://api.ebay.com/oauth/api_scope"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("token request: %w", err)
	}
	req.SetBasicAuth(id, secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	status, body, err := send(cfg.client, req)
	if err != nil {
		return nil, fmt.Errorf("token request: %w", err)
	}
	switch {
	case status == http.StatusBadRequest || status == http.StatusUnauthorized:
		return nil, fmt.Errorf("%w: eBay refuses the credentials (status %d), check %s and %s", errNotConfigured, status, envClientID, envClientSecret)
	case status == http.StatusTooManyRequests:
		return nil, fmt.Errorf("token request: %w", errRateLimited)
	case status < 200 || status > 299:
		return nil, fmt.Errorf("token request: %w", newAPIError(status, body))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
		return nil, errors.New("token request: eBay response without access_token")
	}
	return &session{cfg: cfg, token: tok.AccessToken}, nil
}

// getJSON reads path under the Browse API on EBAY_FR, shipping to shipTo, and decodes the
// response into v. A 429 returns errRateLimited with no retry; any other non-2xx status, an
// *apiError.
func (s *session) getJSON(ctx context.Context, path string, q url.Values, shipTo string, v any) error {
	u := s.cfg.apiURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("eBay call: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("X-EBAY-C-MARKETPLACE-ID", marketplace)
	req.Header.Set("Accept-Language", "fr-FR")
	req.Header.Set("X-EBAY-C-ENDUSERCTX", "contextualLocation=country%3D"+shipTo)
	req.Header.Set("Accept", "application/json")
	status, body, err := send(s.cfg.client, req)
	if err != nil {
		return fmt.Errorf("eBay call: %w", err)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return errRateLimited
	case status < 200 || status > 299:
		return newAPIError(status, body)
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("unreadable eBay response: %w", err)
	}
	return nil
}

// send sends req and reads at most maxBody bytes of the response: a larger response is an
// error, not a cut listing. The error message never repeats the request or its headers.
func send(client *http.Client, req *http.Request) (int, []byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, netError(req.URL.Host, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return 0, nil, netError(req.URL.Host, err)
	}
	if len(body) > maxBody {
		return 0, nil, fmt.Errorf("response from %s over 4 MiB", req.URL.Host)
	}
	return resp.StatusCode, body, nil
}

// netError describes a network failure without the full address *url.Error copies: only the
// host is quoted.
func netError(host string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("timeout reaching %s", host)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("network failure reaching %s: %w", host, err)
}
