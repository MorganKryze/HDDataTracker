#!/usr/bin/env python3
"""Sample connector that follows the v1 contract without network or key.

It is a starting point: copy the folder, replace the hard-coded listings with the call to the real
shop, keep the rest. Standard library only, Python 3.11 or later.
"""

import json
import re
import sys
from typing import TextIO

NAME = "template-python"
VERSION = "0.1.0"
SHOP = "Example shop"

CONTRACT = "1.0"
CRITERIA = ["query", "capacity_gb_min", "capacity_gb_max", "conditions", "max_price", "limit"]

# Exit codes of the contract.
EXIT_OK = 0
EXIT_ERROR = 1
EXIT_BAD_INPUT = 2
EXIT_NOT_FOUND = 3

# Bounds of the contract on the criteria.
MAX_QUERY = 200
MAX_CAPACITY_GB = 1_000_000
MAX_AMOUNT = 1_000_000_000
MAX_LIMIT = 1000
CONDITIONS = ("new", "refurbished", "used")

# MAX_INPUT bounds what is read on stdin: criteria fit in a few hundred characters.
MAX_INPUT = 1 << 20


class BadInput(Exception):
    """Refused request, which exits with code 2."""


def main(argv: list[str], stdin: TextIO, stdout: TextIO, stderr: TextIO) -> int:
    """Execute the operation argv[0] and return the contract's exit code.

    Errors go to stderr, never with the value of an environment variable.
    """
    if not argv:
        print(f"usage: {NAME} describe|search|get", file=stderr)
        return EXIT_BAD_INPUT
    op = argv[0]
    try:
        if op == "describe":
            describe(stdout)
        elif op == "search":
            search(stdin, stdout)
        elif op == "get":
            if not get(stdin, stdout):
                print(f"{NAME}: listing not found", file=stderr)
                return EXIT_NOT_FOUND
        else:
            raise BadInput(f'unknown operation "{op}", expected describe, search or get')
    except BadInput as e:
        print(f"{NAME}: request refused: {e}", file=stderr)
        return EXIT_BAD_INPUT
    except OSError as e:
        print(f"{NAME}: {e}", file=stderr)
        return EXIT_ERROR
    return EXIT_OK


def describe(stdout: TextIO) -> None:
    write_json(
        stdout,
        {
            "contract": CONTRACT,
            "name": NAME,
            "version": VERSION,
            "shop": SHOP,
            "criteria": CRITERIA,
            # A real shop declares its key here, for example
            # "env": [{"name": "MY_SHOP_API_KEY", "required": True}].
            "limits": {"max_results": MAX_LIMIT},
        },
    )


def search(stdin: TextIO, stdout: TextIO) -> None:
    criteria = read_json(stdin)
    if not isinstance(criteria, dict):
        raise BadInput("criteria must be a JSON object")
    validate(criteria)
    limit = criteria.get("limit", 0)
    # This is where a real connector calls the shop, passing the criteria it can filter itself, then
    # pages up to limit. The template filters its samples in memory.
    written = 0
    for listing in SAMPLES:
        if limit and written == limit:
            break
        if matches(listing, criteria):
            write_json(stdout, listing)
            written += 1


def get(stdin: TextIO, stdout: TextIO) -> bool:
    request = read_json(stdin)
    listing_id = request.get("id") if isinstance(request, dict) else None
    if not isinstance(listing_id, str) or not listing_id:
        raise BadInput("field id: empty")
    # This is where a real connector reads the listing by its id. It answers "not found" only if the
    # shop says the listing no longer exists: a network error exits with code 1.
    for listing in SAMPLES:
        if listing["id"] == listing_id:
            write_json(stdout, listing)
            return True
    return False


def is_int(v: object) -> bool:
    # bool is a subclass of int in Python: true is not a number for the contract.
    return type(v) is int


def validate(c: dict) -> None:
    """Refuse the criteria declared in describe that leave the contract. The other keys are
    ignored, as the contract requires."""
    query = c.get("query", "")
    if not isinstance(query, str) or len(query) > MAX_QUERY:
        raise BadInput(f"field query: expected text of at most {MAX_QUERY} characters")
    for key in ("capacity_gb_min", "capacity_gb_max"):
        v = c.get(key, 0)
        if not is_int(v) or not 0 <= v <= MAX_CAPACITY_GB:
            raise BadInput(f"field {key}: expected an integer from 0 to {MAX_CAPACITY_GB}")
    low, high = c.get("capacity_gb_min", 0), c.get("capacity_gb_max", 0)
    if high and low > high:
        raise BadInput(f"field capacity_gb_min: {low} above capacity_gb_max ({high})")
    conditions = c.get("conditions", [])
    if not isinstance(conditions, list) or any(x not in CONDITIONS for x in conditions):
        raise BadInput(f"field conditions: expected a list among {', '.join(CONDITIONS)}")
    price = c.get("max_price")
    if price is not None and not (
        isinstance(price, dict)
        and is_int(price.get("amount"))
        and 1 <= price["amount"] <= MAX_AMOUNT
        and isinstance(price.get("currency"), str)
        and re.fullmatch(r"[A-Z]{3}", price["currency"])
    ):
        raise BadInput("field max_price: expected an integer amount in cents and an ISO 4217 currency (EUR)")
    limit = c.get("limit", 0)
    if not is_int(limit) or not 0 <= limit <= MAX_LIMIT:
        raise BadInput(f"field limit: expected an integer from 0 to {MAX_LIMIT}")


def matches(listing: dict, c: dict) -> bool:
    """Apply the criteria declared in describe."""
    title = listing["title"].lower()
    if any(word not in title for word in c.get("query", "").lower().split()):
        return False
    capacity = listing.get("capacity_gb", 0)
    if c.get("capacity_gb_min") and capacity < c["capacity_gb_min"]:
        return False
    if c.get("capacity_gb_max") and capacity > c["capacity_gb_max"]:
        return False
    if c.get("conditions") and listing["condition"] not in c["conditions"]:
        return False
    # The maximum price applies to the price alone, since shipping may be unknown; a listing in
    # another currency is excluded rather than converted.
    price, limit = listing["price"], c.get("max_price")
    if limit and (price["currency"] != limit["currency"] or price["amount"] > limit["amount"]):
        return False
    return True


def read_json(stdin: TextIO) -> object:
    """Read a single JSON document on stdin; an unreadable input is a refused request."""
    try:
        raw = stdin.read(MAX_INPUT + 1)
    except UnicodeDecodeError:
        raise BadInput("input in invalid UTF-8") from None
    if len(raw) > MAX_INPUT:
        raise BadInput(f"input of more than {MAX_INPUT} characters")
    try:
        return json.loads(raw)
    # ValueError covers JSONDecodeError and the integer of more than 4300 digits; RecursionError,
    # nesting too deep. Without them, the Python traceback would exit with code 1.
    except (ValueError, RecursionError) as e:
        raise BadInput(f"unreadable JSON on stdin ({e})") from None


def write_json(stdout: TextIO, value: object) -> None:
    """Write value on a single line, in readable UTF-8 rather than escapes."""
    stdout.write(json.dumps(value, ensure_ascii=False, separators=(",", ":")) + "\n")


# Sample listings, the same as the Go template's: integer amounts in cents, one unknown shipping
# (None, written null), one used drive.
SAMPLES = [
    {
        "id": "example-1",
        "title": "Seagate IronWolf 8TB NAS hard drive 3.5″ SATA",
        "url": "https://shop.example/listings/example-1",
        "price": {"amount": 15900, "currency": "EUR"},
        "shipping": None,
        "condition": "used",
        "availability": "in_stock",
        "buying_format": "fixed_price",
        "capacity_gb": 8000,
        "form_factor": "3.5",
        "interface": "sata",
        "brand": "Seagate",
        "model": "ST8000VN004",
        "item_country": "FR",
    },
    {
        "id": "example-2",
        "title": "WD Red Plus 12TB NAS hard drive 3.5″ SATA",
        "url": "https://shop.example/listings/example-2",
        "price": {"amount": 23990, "currency": "EUR"},
        "shipping": {"amount": 0, "currency": "EUR"},
        "condition": "new",
        "availability": "in_stock",
        "buying_format": "fixed_price",
        "capacity_gb": 12000,
        "form_factor": "3.5",
        "interface": "sata",
        "brand": "WD",
        "model": "WD120EFBX",
        "item_country": "FR",
    },
    {
        "id": "example-3",
        "title": "Toshiba N300 16TB NAS hard drive 3.5″ SATA, refurbished",
        "url": "https://shop.example/listings/example-3",
        "price": {"amount": 31990, "currency": "EUR"},
        "shipping": {"amount": 990, "currency": "EUR"},
        "condition": "refurbished",
        "condition_text": "Refurbished by the manufacturer, 2 year warranty",
        "availability": "limited",
        "buying_format": "fixed_price",
        "capacity_gb": 16000,
        "form_factor": "3.5",
        "interface": "sata",
        "brand": "Toshiba",
        "model": "HDWG160",
        "item_country": "DE",
    },
]


if __name__ == "__main__":
    # The contract wants UTF-8 on stdin and stdout, whatever locale is passed on (LANG).
    for stream in (sys.stdin, sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8")
    sys.exit(main(sys.argv[1:], sys.stdin, sys.stdout, sys.stderr))
