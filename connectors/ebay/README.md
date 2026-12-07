# eBay France connector

This connector searches eBay France listings through the official Browse API (`EBAY_FR`) and writes them in the format of the [v1 connector contract](../../docs/contract.md).
It requests a token from eBay on every run, keeps it in memory and never writes it anywhere.
Price and shipping are in cents; shipping that eBay does not price stays unknown (`null`), which is not the same as free shipping.
It writes only listings the contract accepts, and says on stderr why it skips the others.

## Create the key

1. Open a developer account on [developer.ebay.com](https://developer.ebay.com).
2. Under "Application Keys", create the **Production** keyset.
3. eBay then asks you to subscribe to account deletion notifications or to be exempted. Choose the exemption: the connector writes no seller name, so the core keeps no eBay user data.
4. Put the App ID in `EBAY_CLIENT_ID` and the Cert ID in `EBAY_CLIENT_SECRET`, in the shell environment:

```sh
export EBAY_CLIENT_ID=...
export EBAY_CLIENT_SECRET=...
```

Neither value ever goes into the repository. The connector does not write them to stderr or into an error message: it names the missing variable, without its value.

## Build

From the repository root:

```sh
make build
```

The connector is written to `bin/ebay`, next to `bin/hddatatracker`. The tests run with no network and no key, on sample responses:

```sh
go test ./connectors/ebay
```

## Check

```sh
./bin/hddatatracker connector check ./bin/ebay
```

The check calls eBay for real, so the key must be in the environment. Without it, `search` exits with code 5 and the check fails.

## Try it without a key

eBay takes at least a day to activate a developer account. Until then, a local fake eBay runs the connector end to end:

```sh
make ebay-demo
```

The target builds the connector with the `ebaydemo` tag into `bin/ebay-demo`, then starts `fakeebay` (`connectors/ebay/fakeebay`), which listens on 127.0.0.1 only. `fakeebay` runs `connector check` on `bin/ebay-demo`, then stops. The check must end with a conforming verdict.

The fake eBay accepts any non-empty credentials. It always serves the same twenty NAS drive listings, whatever the criteria: WD Red Plus, IronWolf Pro, Exos, Ultrastar and N300, including two SMR drives (WD60EFAX, WD40EFAX), two with no known shipping cost and one lot of four. To run a search by hand:

```sh
echo '{"query":"NAS"}' | ./bin/fakeebay ./bin/ebay-demo search
```

The `ebaydemo` build always sends the id `demo` and the secret `demo`. It never reads `EBAY_CLIENT_ID` or `EBAY_CLIENT_SECRET` and does not declare them, so a real key exported in the shell does not go to the fake eBay. Only this build reads `EBAY_DEMO_BASE_URL`, and it accepts only `http://127.0.0.1:<port>`: any other address gives code 2. `bin/ebay` ignores this variable and calls only the eBay API. `go test ./connectors/ebay/fakeebay` replays this run, in CI too.

This mode proves nothing about the real API: only the real proof, `make test-real`, does.

## Criteria

| Criterion | Effect |
| --- | --- |
| `query` | search keywords; required, since eBay refuses a search without keywords (code 2) |
| `conditions` | eBay conditions requested, per the table below; without it, every condition in the table |
| `max_price` | maximum price, in euros only (another currency gives code 2) |
| `ship_to` | shipping country, `FR` by default |
| `limit` | number of listings written, 200 by default, 1,000 at most |

`capacity_gb_min`, `capacity_gb_max`, `form_factor`, `interface`, `class` and `brands` are not sent to eBay: the connector ignores them.

## Conditions

| eBay condition (`conditionId`) | Condition written |
| --- | --- |
| New (1000) | `new` |
| New other (1500), New with defects (1750) | `used` |
| Refurbished (2000, 2010, 2020, 2030, 2500) | `refurbished` |
| Like new (2750), Used (3000), Very good (4000), Good (5000), Acceptable (6000) | `used` |
| For parts or not working (7000) | never requested, never written |
| any other code | `unknown` |

"New other" and "New with defects" count as used: the drive was unboxed, sometimes mounted.

## Call limits

An eBay account gets 5,000 calls a day on the Browse API.

- A search costs one token plus one page per 200 listings (at most one extra page, to make up for skipped listings).
- A read by id (`get`) costs one token plus one call.
- A rate refusal (429) gives code 4, with no retry.

A search stops after 50 s, a read after 15 s.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | success |
| 1 | error: network, timeout, unexpected eBay response, redirect |
| 2 | bad request: unknown operation, unreadable JSON, empty `query`, `max_price` not in euros |
| 3 | listing not found (`get` only) |
| 4 | eBay is limiting calls (429) |
| 5 | not configured: `EBAY_CLIENT_ID` or `EBAY_CLIENT_SECRET` missing, or key refused by eBay |

## Variables passed on

The core passes the connector only the two variables it declares, `EBAY_CLIENT_ID` and `EBAY_CLIENT_SECRET`, plus `PATH`, `HOME`, `TMPDIR`, `LANG` and `LC_ALL`. `HTTPS_PROXY` is not passed on: behind a proxy, the connector cannot reach eBay.

## Known limits

- Listings with variants (several capacities or conditions under one listing) are skipped: their price is that of a single variant, so the price per TB would be wrong.
- No eBay category is imposed: cables, enclosures and adapters can show up among the listings.
- The connector does not check whether another connector declares variables with the same prefix: refusing overlapping prefixes is up to the core, at install time.

## Real proof

```sh
make test-real
```

The proof runs by hand, never in CI. It searches "12TB NAS" deliverable to France (`testdata/real-criteria.json`, 50 listings), checks each line against the contract, reads the first listing by its id, then runs `connector check` with the same criteria. Without a key, it stops before any call with code 2 and shows only the length of the two variables.
