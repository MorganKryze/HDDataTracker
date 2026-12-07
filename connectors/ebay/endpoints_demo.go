//go:build ebaydemo

package main

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// envDemoBaseURL gives the address of the local fake eBay. It exists only under the ebaydemo tag.
const envDemoBaseURL = "EBAY_DEMO_BASE_URL"

// demoCredential replaces the eBay id and secret in this build. The fake eBay accepts any
// non-empty value.
const demoCredential = "demo"

// buildEnv declares only the fake eBay address: without it, the core would not pass it on. The
// credentials are not declared, so the core never passes the real key to this build.
var buildEnv = []contract.EnvVar{{Name: envDemoBaseURL, Required: true}}

// demoBaseRe accepts only 127.0.0.1 over http, with no path and no userinfo: credentials, even
// placeholder ones, cannot go to a remote host.
var demoBaseRe = regexp.MustCompile(`^http://127\.0\.0\.1:([0-9]{1,5})$`)

// buildEndpoints replaces the eBay addresses with those of the local fake eBay, and the
// credentials with demoCredential: a real key exported in the shell is never read, even when the
// binary is run by hand.
func buildEndpoints(cfg config) (config, error) {
	base := cfg.getenv(envDemoBaseURL)
	m := demoBaseRe.FindStringSubmatch(base)
	if m == nil {
		return cfg, fmt.Errorf("%w: %s must be http://127.0.0.1:<port>, this build only talks to the local fake eBay", errBadInput, envDemoBaseURL)
	}
	if port, _ := strconv.Atoi(m[1]); port < 1 || port > 65535 {
		return cfg, fmt.Errorf("%w: %s holds a port outside 1 to 65535", errBadInput, envDemoBaseURL)
	}
	getenv := cfg.getenv
	cfg.getenv = func(k string) string {
		if k == envClientID || k == envClientSecret {
			return demoCredential
		}
		return getenv(k)
	}
	cfg.tokenURL = base + "/identity/v1/oauth2/token"
	cfg.apiURL = base + "/buy/browse/v1"
	return cfg, nil
}
