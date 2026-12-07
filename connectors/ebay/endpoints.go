//go:build !ebaydemo

package main

import "github.com/MorganKryze/HDDataTracker/contract"

// buildEnv est vide hors démonstration : le connecteur ne déclare que ses identifiants.
var buildEnv []contract.EnvVar

// buildEndpoints garde les adresses eBay fixes : aucune variable ne les change dans ce build.
func buildEndpoints(cfg config) (config, error) { return cfg, nil }
