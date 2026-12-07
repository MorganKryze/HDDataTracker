# Go connector template

A sample connector, written in Go, that follows the [v1 connector contract](../../docs/contract.md).
It returns three hard-coded listings, without network or key, and applies the criteria `query`, `capacity_gb_min`, `capacity_gb_max`, `conditions`, `max_price` and `limit`.
To write a shop's connector, copy this folder and replace the sample listings with the call to the shop: the comments in `main.go` mark the spot.
Its tests validate its output with the core's `contract` package, the one `hddatatracker connector check` uses.

## Build

From the repository root:

```sh
go build -o template-go ./connectors/template-go
```

The tests run without network:

```sh
go test ./connectors/template-go
```

## Try it by hand

```sh
./template-go describe
echo '{"query": "NAS hard drive", "capacity_gb_min": 12000, "limit": 5}' | ./template-go search
echo '{"id": "example-2"}' | ./template-go get
echo '{"id": "absent"}' | ./template-go get; echo $?
```

The last command writes nothing on stdout and exits with code 3.

## Check

```sh
hddatatracker connector check ./template-go
```

The check runs the contract's operations in order and stops at the first failed step, with its reason.

## Move the folder out of the repository

The template lives in the core's module. To turn it into a standalone connector, copy the folder elsewhere, then:

```sh
go mod init github.com/example/my-shop-connector
go get github.com/MorganKryze/HDDataTracker/contract@latest
go build -o my-shop .
```

Then change `name`, `version` and `shop` at the top of `main.go`. The name follows the contract's format: lowercase letters, digits and hyphens, 40 characters at most, no leading hyphen and no two hyphens in a row.

## Rules to keep

- Nothing secret on stderr: no key, no token, no value of an environment variable. Naming the variable is enough ("MY_SHOP_API_KEY missing").
- A key is declared in the `env` of `describe`, under the connector's prefix: its name in capitals, hyphens turned into underscores, followed by an underscore (`my-shop` declares `MY_SHOP_API_KEY`). A variable without this prefix gets the connector refused. The core passes the declared variables to `search` and `get`, none to `describe`, which must answer without a key. `PATH`, `HOME`, `TMPDIR`, `LANG` and `LC_ALL` always pass and are not declared.
- Amounts are integers in cents. An unknown shipping is written `null`, unlike `0` (free).
- Exit codes: 0 success, 1 error, 2 request refused, 3 listing not found (`get` only), 4 rate limit reached, 5 not configured. Code 3 comes out only if the shop says the listing no longer exists; a network error or a timeout exits with 1.
- Timeouts: 10 s for `describe`, 60 s for `search`, 20 s for `get`. Past that, the core stops the connector and every process it started. A search that pages stops at `limit` listings.

## Publish in the hub

Once the connector lives in its own repository and `hddatatracker connector check` says it conforms, open a pull request on HDDataTracker that adds its entry to `hub/index.json`. The shape of the entry is in the "Publishing in the hub" section of the [contract](../../docs/contract.md#publishing-in-the-hub).
