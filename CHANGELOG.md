# Changelog

What changes from one version of HDDataTracker to the next, newest first. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow [Semantic Versioning](https://semver.org/). The GitHub Release of each tag takes the section of its version, as written here.

## Versions

HDDataTracker and the connector contract each have their own number.

- HDDataTracker follows SemVer, with `vX.Y.Z` tags. A `vX.Y.Z-rc.N` tag is a pre-release: its GitHub Release is marked as such and takes the `X.Y.Z` section. While the major version is 0, a minor may break the command line's usage.
- The connector contract has its own version, `MAJOR.MINOR`, described in [docs/contract.md](https://github.com/MorganKryze/HDDataTracker/blob/main/docs/contract.md). Each version section below says which contract this core speaks. A contract minor needs at least a HDDataTracker minor; a contract major needs a HDDataTracker major, from 1.0 on.

## [Unreleased]

Connector contract: 1.0.

### Added

- The connector contract, version 1.0, in [docs/contract.md](https://github.com/MorganKryze/HDDataTracker/blob/main/docs/contract.md): a connector is a standalone program, in any language, that answers `describe`, `search` and `get`, one JSON listing per line, with fixed exit codes and bounds.
- The Go `contract` package, which reads and validates a connector's description, its criteria and its listings, and refuses anything that leaves the contract, naming the faulty field.
- A bounded runner: timeout per operation, capped size and number of lines, environment reduced to the variables the connector declares under its prefix, the whole process group stopped on expiry or on a signal.
- The `hddatatracker connector check <path>` command, which runs a connector through each operation of the contract and gives a verdict. The `--criteria` option reads the criteria from a JSON file. It exits with 0 if the connector conforms, 1 otherwise, 130 if it is interrupted.
- The `hddatatracker version` command, which prints the version of HDDataTracker and the contract's. A binary installed with `go install` prints its module's version.
- Two conforming connector templates, without network or key: in Go, and in Python 3.11 or later with the standard library only.
- The hub index, `hub/index.json`, in format 1: the list of known connectors, read as data.
- The command line in English, in its own words: help, options, errors and unknown commands. Messages are not part of the contract: rewording them leaves the contract at 1.0.
- The eBay connector, in [connectors/ebay](https://github.com/MorganKryze/HDDataTracker/blob/main/connectors/ebay/README.md): searches eBay France through the official Browse API and reads a listing by id. `make build` builds it as `bin/ebay`, and it is the first entry of the hub. `make ebay-demo` runs it end to end against a local fake eBay, without a key. `make test-real` checks it against the real API, by hand only, never in CI.
- CI (Go and Python), CodeQL and Dependabot; `make check-templates` checks both templates with the command line.
- Version releases: `make dist` builds the binaries for darwin and linux, on amd64 and arm64, with their `SHA256SUMS`; `make release-check` checks a version before its tag; a `vX.Y.Z` tag publishes the GitHub Release with its binaries, their sums and a provenance attestation. [docs/releasing.md](https://github.com/MorganKryze/HDDataTracker/blob/main/docs/releasing.md) describes the steps.

[Unreleased]: https://github.com/MorganKryze/HDDataTracker/commits/main
