# Connector contract, version 1.0

A connector is a standalone program, written in any language, that HDDataTracker runs to search a shop for hard drive listings.
This document says what the connector receives, what it returns and what the core accepts.
The core treats everything a connector writes as untrusted input: timeout, bounded output, minimal environment, every listing validated.
Contract version: `1.0`. A 1.x connector is accepted by any 1.x core.

## Operations

The connector receives the operation as its first argument. It reads its input on stdin, writes its answer on stdout and keeps stderr for free text meant for a human.

| Operation | Call | Input (stdin) | Output (stdout) | Timeout |
| --- | --- | --- | --- | --- |
| introduce itself | `<connector> describe` | nothing | a JSON object: `contract` (`"1.0"`), `name`, `version`, `shop`, `criteria` (keys understood), `env` (required variables), `limits` (requests per day, max results) | 10 s |
| search | `<connector> search` | a JSON object of criteria | one JSON listing per line, zero lines if nothing | 60 s |
| read by id | `<connector> get` | `{"id": "..."}` | exactly one listing, or nothing with code 3 if it is gone | 20 s |

Every operation is required. `get` serves to track the price of a listing already seen.

### Answer to `describe`

```json
{
  "contract": "1.0",
  "name": "my-shop",
  "version": "0.1.0",
  "shop": "My shop",
  "criteria": ["query", "capacity_gb_min", "limit"],
  "env": [{"name": "MY_SHOP_API_KEY", "required": true}],
  "limits": {"requests_per_day": 5000, "max_results": 1000}
}
```

- `contract`: the contract version spoken, of the form `1.x`. Another major version or an unreadable version gets the connector refused.
- `name`: lowercase letters, digits and hyphens, 40 characters at most, no leading hyphen and no two hyphens in a row.
- `version`, `shop`: non empty text, not made only of spaces.
- `criteria`: the criteria keys the connector applies, among those of the next section.
- `env`: the environment variables the connector needs. Names in `A-Z`, `0-9` and `_`, starting with a letter. Each name starts with the connector's prefix, its name in capitals with hyphens turned into underscores, followed by an underscore: `ebay` declares `EBAY_CLIENT_ID`, `my-shop` declares `MY_SHOP_API_KEY`. A variable without this prefix gets the connector refused. `PATH`, `HOME`, `TMPDIR`, `LANG` and `LC_ALL` are not declared: they are always passed on.
- `limits`: optional integers, zero or more.

`describe` runs without any declared variable: a connector must be able to introduce itself without a key.

## Criteria

The search receives a JSON object on stdin. Every criterion is optional. A connector ignores the keys it does not understand and declares in `describe` the ones it applies.

| Key | Value |
| --- | --- |
| `query` | free text, 200 characters at most |
| `capacity_gb_min`, `capacity_gb_max` | integers in GB, the minimum does not exceed the maximum |
| `form_factor` | `3.5` or `2.5` |
| `interface` | `sata` or `sas` |
| `class` | `nas`, `enterprise` or `desktop` |
| `brands` | list of brands |
| `conditions` | list among `new`, `refurbished`, `used` |
| `max_price` | `{"amount": <cents>, "currency": "EUR"}` |
| `ship_to` | ISO 3166 country code in two capitals; the core sends `FR` by default |
| `limit` | number of listings wanted, from 1 to 1,000; the connector pages by itself |

The core refuses invalid criteria before it starts the connector.

Example: `{"query": "NAS hard drive", "capacity_gb_min": 12000, "ship_to": "FR", "limit": 50}`

## Listing

A listing is a JSON object on a single line. Unknown fields are ignored.

| Field | Required | Rule |
| --- | --- | --- |
| `id` | yes | the shop's identifier, 256 bytes at most (the `\|` character is allowed) |
| `title` | yes | 500 characters at most |
| `url` | yes | absolute https address, 2,048 bytes at most. Host in ASCII letters, digits, hyphens and dots (an international name is written in punycode `xn--`), no credentials before the host, port from 1 to 65,535 |
| `price` | yes | `{"amount": <cents, integer > 0>, "currency": "EUR"}` |
| `shipping` | no | same shape, `0` = free, `null` or absent = unknown to the requested country |
| `condition` | yes | `new`, `refurbished`, `used`, `unknown` |
| `condition_text`, `brand`, `model` | no | the shop's free text, 500 characters at most |
| `seller` | no | `name`, `feedback_percent` (0 to 100), `feedback_count` |
| `availability` | no | `in_stock`, `limited`, `out_of_stock`, `unknown` |
| `buying_format` | no | `fixed_price`, `auction` |
| `capacity_gb`, `form_factor`, `interface`, `item_country`, `ends_at` | no | structured hints; the core works them out from the title when they are missing |

Details:

- `id`, `title` and `seller.name`, when the seller is given, are neither empty nor made only of spaces.
- Amounts are integers in cents, never decimals: `189.90` is written `18990`. An amount goes from 1 (0 for `shipping`) to 1,000,000,000 cents. The currency is an ISO 4217 code in three capitals.
- `capacity_gb` is an integer in GB, `form_factor` and `interface` take the values of the criteria, `item_country` is an ISO 3166 country code in two capitals, `ends_at` an RFC 3339 date (`2026-12-31T10:00:00Z`).

Example:

```json
{"id":"a-1","title":"Seagate IronWolf 8TB","url":"https://shop.example/a-1","price":{"amount":15900,"currency":"EUR"},"shipping":null,"condition":"used","capacity_gb":8000}
```

A line that is not a valid listing is rejected, with its number and its reason, and the other listings are kept: broken JSON, invalid UTF-8, missing required field, wrong type, bound exceeded, non https address, amount not an integer or out of bounds, value outside its list, id already received.

## Text rule

Text fields follow an allowlist: only visible characters (letters, marks, digits, punctuation, symbols) and the spaces of the Unicode category Zs pass. No-break spaces are therefore allowed.

A line is rejected if one of its texts contains:

- a control character (Cc), tab and newline included;
- an invisible format character (Cf): direction control, zero width, soft hyphen;
- a line separator (Zl) or a paragraph separator (Zp);
- a private use character (Co), a surrogate (Cs) or a noncharacter;
- a graphic but invisible character: hangul filler (U+3164), default ignorable code point (U+034F), variation selector (U+FE00 to U+FE0F, U+E0100 to U+E01EF).

One exception: the emoji selector U+FE0F passes, once, right after a visible character that is neither a space, nor a mark, nor a selector. It keeps the emoji of a title. A run of selectors, which would hide data under a harmless looking title, stays refused.

A denylist would one day let through an invisible character that fools the display. The price of this rule: a title that holds a legitimate exotic character is rejected whole.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | success |
| 1 | error |
| 2 | request refused (invalid input) |
| 3 | listing not found (`get` only) |
| 4 | rate limit reached |
| 5 | not configured, for example a missing key |

Only code 3 from `get` says a listing is gone. A timeout, an error or an empty output say nothing about the listing: it stays tracked. A non zero code is never read as a complete result.

Stderr is free text for a human. It never holds a key.

## Default bounds

| Bound | Value | What the core does |
| --- | --- | --- |
| timeout | 10 s `describe`, 60 s `search`, 20 s `get` | stops the connector and every process it started, reports a timeout, never an empty result |
| line | 64 KiB | rejects the line and goes on |
| output | 8 MiB | stops the connector, keeps the valid listings already read, marks the result truncated |
| listings | 1,000 per search | same thing |
| stderr | 8 KiB | keeps 8 KiB at most, drains the rest without blocking the connector |

The core may tune these bounds per call without changing the contract.

## Environment passed on

The core starts the connector without a shell, with a minimal environment:

- always `PATH`, `HOME`, `TMPDIR`, `LANG` and `LC_ALL`;
- for `search` and `get`, also the variables declared in `env` by `describe`;
- for `describe`, no declared variable.

No other variable passes. The core never writes the value of a variable, only its name. Installing a connector shows the variables it declares.

Secret isolation stops at the current user: a process started by the same user can read its parent's environment (`ps -E` on macOS, `/proc/<pid>/environ` on Linux). The minimal environment keeps a clumsy connector from receiving a key not meant for it, and makes visible what each one receives. It does not stop a hostile connector.

## Version rules

- A minor version (`1.1`, `1.2`) only adds optional fields. A 1.1 connector stays readable by a 1.0 core, which ignores what it does not know.
- A major version (`2.0`) is an incompatible change: it has its own document, and the core refuses a connector whose major version is not its own, naming both versions.
- The contract version is independent of HDDataTracker's. `hddatatracker version` prints both, and each HDDataTracker version says in the [CHANGELOG](../CHANGELOG.md) which contract it speaks. [releasing.md](releasing.md#two-numbers) says how the two numbers move together.

## Publishing in the hub

The hub is the list of known connectors, in `hub/index.json`. It is data: the core neither downloads nor runs anything from the hub.

To publish a connector, open a pull request that adds one entry, a single one per pull request:

```json
{
  "name": "my-shop",
  "repo": "https://github.com/example/my-shop-connector",
  "contract": "1.0",
  "shop": "My shop",
  "description": "Hard drive listings from My shop"
}
```

`name` follows the format of `describe` and stays unique in the index, `repo` is an https address, `contract` a readable version, `shop` a non empty text. Before opening the pull request, `hddatatracker connector check <path>` must say the connector conforms.

## History

| Version | Date | Change |
| --- | --- | --- |
| 1.0 | 2026-12-07 | first version |
