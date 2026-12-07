//go:build ebaydemo

package main

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// envDemoBaseURL donne l'adresse du faux eBay local. Elle n'existe que sous le tag ebaydemo.
const envDemoBaseURL = "EBAY_DEMO_BASE_URL"

// demoCredential remplace l'identifiant et le secret eBay dans ce build. Le faux eBay accepte
// toute valeur non vide.
const demoCredential = "demo"

// buildEnv ne déclare que l'adresse du faux eBay : sans elle, le cœur ne la transmettrait pas.
// Les identifiants ne sont pas déclarés, donc le cœur ne transmet jamais la vraie clé à ce build.
var buildEnv = []contract.EnvVar{{Name: envDemoBaseURL, Required: true}}

// demoBaseRe n'admet que 127.0.0.1 en http, sans chemin ni identifiants : les identifiants,
// même factices, ne peuvent pas partir vers un hôte distant.
var demoBaseRe = regexp.MustCompile(`^http://127\.0\.0\.1:([0-9]{1,5})$`)

// buildEndpoints remplace les adresses eBay par celles du faux eBay local, et les identifiants
// par demoCredential : une vraie clé exportée dans le shell n'est jamais lue, même quand le
// binaire est lancé à la main.
func buildEndpoints(cfg config) (config, error) {
	base := cfg.getenv(envDemoBaseURL)
	m := demoBaseRe.FindStringSubmatch(base)
	if m == nil {
		return cfg, fmt.Errorf("%w\u202f: %s doit valoir http://127.0.0.1:<port>, ce build ne parle qu'au faux eBay local", errBadInput, envDemoBaseURL)
	}
	if port, _ := strconv.Atoi(m[1]); port < 1 || port > 65535 {
		return cfg, fmt.Errorf("%w\u202f: %s porte un port hors de 1 à 65535", errBadInput, envDemoBaseURL)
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
