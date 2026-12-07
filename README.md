<div align="center">

# HDDataTracker

**Hard drives from several shops, compared by price per TB, shipping included.**

[![CI](https://github.com/MorganKryze/HDDataTracker/actions/workflows/ci.yml/badge.svg)](https://github.com/MorganKryze/HDDataTracker/actions/workflows/ci.yml)
[![CodeQL](https://github.com/MorganKryze/HDDataTracker/actions/workflows/codeql.yml/badge.svg)](https://github.com/MorganKryze/HDDataTracker/actions/workflows/codeql.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-1F4FA8.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![Connector contract](https://img.shields.io/badge/connector%20contract-1.0-1B2230.svg)](docs/contract.md)

</div>

Replacing the drives of a NAS means comparing listings that look nothing alike: price with or without shipping, condition given as free text, capacity hidden in the title, recording technology rarely stated.
HDDataTracker brings these listings to one shape, to compare them by price per TB and track the ones you set aside until you buy.

Each shop goes through a connector: a standalone program, written in any language, that HDDataTracker runs and whose every listing it validates. Adding a shop does not touch the core.

> [!NOTE]
> The project is starting. On `main` today: the connector contract, its check, two templates and the eBay connector. Search, comparison and tracking are in progress (see the [roadmap](#roadmap)).

## What works today

- **The [connector contract, version 1.0](docs/contract.md)**: operations `describe`, `search` and `get`, criteria as JSON on stdin, one JSON listing per line on stdout, exit codes.
- **Validation of every listing**: required fields, integer amounts in cents, https addresses, text without invisible characters. An invalid line is rejected with its reason, the others are kept.
- **A bounded runner**: timeout per operation, capped output, minimal environment, the connector and all its processes stopped.
- **`hddatatracker connector check`**, which says whether a connector follows the contract, and why not.
- **Two conforming connector templates**, [in Go](connectors/template-go/README.md) and [in Python](connectors/template-python/README.md), without network or key.
- **The [eBay France connector](connectors/ebay/README.md)**, on the official Browse API, with a demo against a local fake eBay that needs no key (`make ebay-demo`).
- **The hub**, [`hub/index.json`](hub/index.json): the list of published connectors, with the eBay connector as its first entry.

## Install

> [!NOTE]
> No version is released yet. Until 0.1.0, install with Go or build from source (see "Quick start").

### Released binary

Each version publishes on [GitHub Releases](https://github.com/MorganKryze/HDDataTracker/releases) a binary for macOS and Linux, on amd64 and arm64, with the `SHA256SUMS` file. Example for 0.1.0 on an Apple Silicon Mac (replace `darwin-arm64` with `darwin-amd64`, `linux-amd64` or `linux-arm64`):

```sh
v=0.1.0; bin=hddatatracker-darwin-arm64
curl -fsSLO "https://github.com/MorganKryze/HDDataTracker/releases/download/v$v/$bin"
curl -fsSLO "https://github.com/MorganKryze/HDDataTracker/releases/download/v$v/SHA256SUMS"
shasum -a 256 -c SHA256SUMS --ignore-missing
chmod +x "$bin" && sudo mv "$bin" /usr/local/bin/hddatatracker
hddatatracker version
```

`shasum` must answer `OK`: otherwise, do not run the binary. Each file also carries a provenance attestation, which `gh attestation verify "$bin" --repo MorganKryze/HDDataTracker` checks.

### With Go

You need Go at the version in `go.mod`:

```sh
go install github.com/MorganKryze/HDDataTracker/cmd/hddatatracker@latest
```

The binary goes to `$(go env GOPATH)/bin`, and `hddatatracker version` prints the installed version.

## Quick start

You need Go 1.27 and `make`; `python3` 3.11 or later for the Python template.

```sh
git clone https://github.com/MorganKryze/HDDataTracker.git
cd HDDataTracker
make build
./bin/hddatatracker connector check ./connectors/template-python/connector.py
```

```text
describe        OK     template-python 0.1.0, shop "Example shop", contract 1.0, no key
search          OK     valid listings: 3
get             OK     reading "example-1"
get unknown id  OK     code 3 received
Verdict: conforms to contract 1.0
```

The check runs each operation of the contract in order and stops at the first failed step, with its reason. `--criteria <file>` replaces the default search criteria; `make check-templates` checks both templates at once.

## eBay connector

The repository ships an eBay France connector, built by `make build` into `bin/ebay`. It reads listings through the official Browse API and needs an eBay key, read from `EBAY_CLIENT_ID` and `EBAY_CLIENT_SECRET`. [Its README](connectors/ebay/README.md) covers how to create the key, the criteria it applies and its exit codes.

### Try without a key

```sh
make ebay-demo
```

The target builds a demo version of the connector into `bin/ebay-demo` and checks it against a local fake eBay, which listens on 127.0.0.1 only and serves twenty NAS drive listings. The check must end with `Verdict: conforms to contract 1.0`. The demo build never reads `EBAY_CLIENT_ID` or `EBAY_CLIENT_SECRET`, so a real key in the shell never reaches the fake eBay. This mode proves nothing about the real API.

### Real proof

```sh
make test-real
```

With the key in the environment, the proof searches eBay for real, checks each listing against the contract, reads one by its id, then runs `connector check`. It runs by hand, never in CI. Without a key, it stops before any call and shows only the length of each variable, never its value.

## How connectors work

HDDataTracker starts the connector without a shell, with the operation as its first argument:

| Operation | Input (stdin) | Output (stdout) | Timeout |
| --- | --- | --- | --- |
| `describe` | nothing | name, version, shop, criteria applied, required variables | 10 s |
| `search` | a JSON object of criteria | one JSON listing per line | 60 s |
| `get` | `{"id": "..."}` | one listing, or code 3 if it is gone | 20 s |

Everything a connector writes is treated as untrusted input. A connector receives only the environment variables it declares, and none for `describe`.
Fields, bounds, exit codes and version rules are in [docs/contract.md](docs/contract.md).

## Write your own connector

1. Copy a template, [Go](connectors/template-go/README.md) or [Python](connectors/template-python/README.md), into your own repository.
2. Replace the sample listings with the call to the shop.
3. Run `hddatatracker connector check` until the verdict says it conforms.
4. Open a pull request that adds an entry to [`hub/index.json`](hub/index.json).

The step by step guide: [docs/connectors.md](docs/connectors.md).

## Documentation

| Need | Pages |
| --- | --- |
| Write a connector | [Writing a connector](docs/connectors.md), [Connector contract](docs/contract.md), [Go template](connectors/template-go/README.md), [Python template](connectors/template-python/README.md) |
| Follow the versions | [Changelog](CHANGELOG.md), [Releasing a version](docs/releasing.md) |
| Take part | [Contributing](CONTRIBUTING.md), [Security](SECURITY.md) |

[docs/README.md](docs/README.md) lists every page with one line on each.

## Roadmap

Nothing below is on `main` yet.

| Feature | State |
| --- | --- |
| Search: local listing index, filters, price per TB shipping included | in progress |
| Local web interface and REST API on 127.0.0.1 | planned |
| NAS configuration comparison, by price per usable TB | planned |
| Kanban of tracked listings, driven the same way from the CLI, the API and the web | planned |
| Price tracking and a reliability score per model | planned |
| Alerts through ntfy | planned |

## Contributing

Issues and pull requests are welcome: [CONTRIBUTING.md](CONTRIBUTING.md) says how to build, test and write a commit. A vulnerability, or a connector that behaves in a hostile way, is reported in private: see [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE).

Colophon: designed and built with the help of Claude Code.
