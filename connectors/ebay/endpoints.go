//go:build !ebaydemo

package main

import "github.com/MorganKryze/HDDataTracker/contract"

// buildEnv déclare les identifiants eBay, que le cœur transmet au connecteur.
var buildEnv = []contract.EnvVar{
	{Name: envClientID, Required: true},
	{Name: envClientSecret, Required: true},
}

// buildEndpoints garde les adresses eBay fixes : aucune variable ne les change dans ce build.
func buildEndpoints(cfg config) (config, error) { return cfg, nil }
