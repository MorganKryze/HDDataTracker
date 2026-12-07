# Writing a connector

A connector adds a shop to HDDataTracker without touching the core.
This page follows an author's path: start from a template, wire it to the shop, check it, publish it in the hub.
The exact rules are in the [contract](contract.md); when in doubt, the contract decides.

## Pick a template

| Template | Requirements | Starting point |
| --- | --- | --- |
| [Go](../connectors/template-go/README.md) | Go 1.27 | `main.go`, a binary to build; its tests validate the output with the core's `contract` package |
| [Python](../connectors/template-python/README.md) | Python 3.11 or later, standard library only | `connector.py`, one executable file with no dependency |

Both return the same three sample listings, without network or key, and apply the criteria `query`, `capacity_gb_min`, `capacity_gb_max`, `conditions`, `max_price` and `limit`.
Another language works too: the core only runs an executable that reads stdin and writes stdout.

## Wire the shop

1. Copy the template folder into a new repository.
2. Change the name, the version and the shop at the top of the file. The name holds lowercase letters, digits and hyphens, 40 characters at most.
3. Replace the sample listings with the call to the shop in `search` and `get`: the template's comments mark the spot.
4. Declare in `criteria` only the criteria you apply, and in `env` the keys you need, under the connector's prefix (`my-shop` declares `MY_SHOP_API_KEY`).

The rules that most often get a connector refused:

- a decimal amount instead of an integer in cents (`18990`, not `189.90`);
- an unknown shipping written `0` instead of `null`: `0` means free;
- a code 3 returned on a network error: only a `get` for which the shop says the listing no longer exists exits with 3;
- a key, a token or the value of a variable written to stderr;
- a `describe` that requires a key: it must answer without any variable.

## Check

```sh
hddatatracker connector check <path>
```

The check runs `describe`, `search`, `get`, then `get` with an unknown id, and stops at the first failed step with its reason.
By default it searches for 5 "NAS hard drive" listings shippable to France; `--criteria <file>` gives other criteria, useful when the shop needs a precise query.
A connector that needs a key reads it from the environment: the check names each declared variable and says whether it is set, never showing its value.

## Publish in the hub

The hub, [`hub/index.json`](../hub/index.json), lists the known connectors. The core neither downloads nor runs anything from it: it is data.

1. Publish the connector in its own repository, with a README that says how to build it and which variables it expects.
2. Get the verdict "conforms to contract 1.0".
3. Open a pull request on HDDataTracker that adds a single entry to `hub/index.json`, in the shape described in the [contract](contract.md#publishing-in-the-hub).

`go test ./internal/hub` reads the index back: an unknown key, a duplicate name or an address that is not https fails the test, and so the pull request's CI.
