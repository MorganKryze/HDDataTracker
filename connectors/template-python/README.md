# Python connector template

A sample connector, written in Python, that follows the [v1 connector contract](../../docs/contract.md).
It returns the same three hard-coded listings as the Go template, without network or key, and applies the criteria `query`, `capacity_gb_min`, `capacity_gb_max`, `conditions`, `max_price` and `limit`.
To write a shop's connector, copy this folder and replace the sample listings with the call to the shop: the comments in `connector.py` mark the spot.
It fits in one file, with no dependency.

## Requirements

Python 3.11 or later, standard library only: nothing to install. The file is executable and starts with `#!/usr/bin/env python3`.

## Try it by hand

From this folder:

```sh
./connector.py describe
echo '{"query": "NAS hard drive", "capacity_gb_min": 12000, "limit": 5}' | ./connector.py search
echo '{"id": "example-2"}' | ./connector.py get
echo '{"id": "absent"}' | ./connector.py get; echo $?
```

The last command writes nothing on stdout and exits with code 3.

The tests run without network:

```sh
python3 -m unittest -v
```

## Check

From the repository root:

```sh
hddatatracker connector check ./connectors/template-python/connector.py
```

The check runs the contract's operations in order and stops at the first failed step, with its reason. It runs the file itself: the file must stay executable (`chmod +x connector.py`, and `git update-index --chmod=+x connector.py` once git tracks it).

## Adapt

Change `NAME`, `VERSION` and `SHOP` at the top of `connector.py`. The name follows the contract's format: lowercase letters, digits and hyphens, 40 characters at most, no leading hyphen and no two hyphens in a row.
Then replace `SAMPLES` with the call to the shop in `search` and `get`, and list in `CRITERIA` only the criteria you apply.

## Rules to keep

- Nothing secret on stderr: no key, no token, no value of an environment variable. Naming the variable is enough ("MY_SHOP_API_KEY missing").
- A key is declared in the `env` of `describe`, under the connector's prefix: its name in capitals, hyphens turned into underscores, followed by an underscore (`my-shop` declares `MY_SHOP_API_KEY`). A variable without this prefix gets the connector refused. The core passes the declared variables to `search` and `get`, none to `describe`, which must answer without a key. `PATH`, `HOME`, `TMPDIR`, `LANG` and `LC_ALL` always pass and are not declared.
- Amounts are integers in cents, never floats: `15900`, not `159.0`. An unknown shipping is written `null` (`None` in Python), unlike `0` (free).
- One listing per line: `json.dumps(..., ensure_ascii=False)` then a newline. The template forces UTF-8 on stdin and stdout, whatever locale it receives.
- Exit codes: 0 success, 1 error, 2 request refused, 3 listing not found (`get` only), 4 rate limit reached, 5 not configured. Code 3 comes out only if the shop says the listing no longer exists; a network error or a timeout exits with 1.
- Timeouts: 10 s for `describe`, 60 s for `search`, 20 s for `get`. Past that, the core stops the connector and every process it started. A search that pages stops at `limit` listings.

## Publish in the hub

Once the connector lives in its own repository and `hddatatracker connector check` says it conforms, open a pull request on HDDataTracker that adds its entry to `hub/index.json`. The shape of the entry is in the "Publishing in the hub" section of the [contract](../../docs/contract.md#publishing-in-the-hub).
