package main

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// TestNormalBuildIgnoresDemoBaseURL: without the ebaydemo tag, EBAY_DEMO_BASE_URL is not declared
// and diverts no call. Otherwise the credentials would go to the address it gives.
func TestNormalBuildIgnoresDemoBaseURL(t *testing.T) {
	local := searchFixture(t)
	env := map[string]string{
		envClientID:          testClientID,
		envClientSecret:      testClientSecret,
		"EBAY_DEMO_BASE_URL": strings.Replace(local.cfg.apiURL, "https://", "http://", 1),
	}
	cfg := defaultConfig()
	cfg.getenv = func(k string) string { return env[k] }
	var mu sync.Mutex
	var hosts []string
	cfg.client = newHTTPClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		hosts = append(hosts, r.URL.Host)
		mu.Unlock()
		return nil, errors.New("network cut by the test")
	}))

	for _, op := range []struct{ name, input string }{
		{"search", `{"query":"12TB NAS"}`},
		{"get", `{"id":"v1|110000000003|0"}`},
	} {
		hosts = nil
		code, _, errOut := call(t, cfg, op.name, op.input)
		if code != contract.ExitError {
			t.Errorf("%s: code %d, expected 1 (network cut); stderr %q", op.name, code, errOut)
		}
		if !slices.Equal(hosts, []string{"api.ebay.com"}) {
			t.Errorf("%s: hosts called %v, expected api.ebay.com only", op.name, hosts)
		}
	}
	for _, path := range paths {
		if n := local.count(path); n != 0 {
			t.Errorf("%d calls to %s on the EBAY_DEMO_BASE_URL address", n, path)
		}
	}

	_, out, _ := call(t, cfg, "describe", "")
	if strings.Contains(out, "EBAY_DEMO_BASE_URL") {
		t.Errorf("describe declares EBAY_DEMO_BASE_URL: %s", out)
	}
}
