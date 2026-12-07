//go:build !ebaydemo

package main

import "github.com/MorganKryze/HDDataTracker/contract"

// buildEnv declares the eBay credentials, which the core passes to the connector.
var buildEnv = []contract.EnvVar{
	{Name: envClientID, Required: true},
	{Name: envClientSecret, Required: true},
}

// buildEndpoints keeps the eBay addresses fixed: no variable changes them in this build.
func buildEndpoints(cfg config) (config, error) { return cfg, nil }
