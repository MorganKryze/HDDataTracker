#!/usr/bin/env python3
"""Connecteur d'exemple qui respecte le contrat v1 sans réseau ni clé.

Il sert de point de départ : copier le dossier, remplacer les annonces en dur par l'appel à la
vraie boutique, garder le reste. Bibliothèque standard seule, Python 3.11 au moins.
"""

import json
import re
import sys
from typing import TextIO

NAME = "template-python"
VERSION = "0.1.0"
SHOP = "Boutique d'exemple"

CONTRACT = "1.0"
CRITERIA = ["query", "capacity_gb_min", "capacity_gb_max", "conditions", "max_price", "limit"]

# Codes de sortie du contrat.
EXIT_OK = 0
EXIT_ERROR = 1
EXIT_BAD_INPUT = 2
EXIT_NOT_FOUND = 3

# Bornes du contrat sur les critères.
MAX_QUERY = 200
MAX_CAPACITY_GB = 1_000_000
MAX_AMOUNT = 1_000_000_000
MAX_LIMIT = 1000
CONDITIONS = ("new", "refurbished", "used")

# MAX_INPUT borne ce qui est lu sur stdin : des critères tiennent en quelques centaines de caractères.
MAX_INPUT = 1 << 20

SPACE = " "  # espace fine insécable, avant les deux-points des messages


class BadInput(Exception):
    """Demande refusée, qui sort avec le code 2."""


def main(argv: list[str], stdin: TextIO, stdout: TextIO, stderr: TextIO) -> int:
    """Exécute l'opération argv[0] et rend le code de sortie du contrat.

    Les erreurs vont sur stderr, en français, sans jamais la valeur d'une variable d'environnement.
    """
    if not argv:
        print(f"usage{SPACE}: {NAME} describe|search|get", file=stderr)
        return EXIT_BAD_INPUT
    op = argv[0]
    try:
        if op == "describe":
            describe(stdout)
        elif op == "search":
            search(stdin, stdout)
        elif op == "get":
            if not get(stdin, stdout):
                print(f"{NAME}{SPACE}: annonce introuvable", file=stderr)
                return EXIT_NOT_FOUND
        else:
            raise BadInput(f"opération inconnue «{SPACE}{op}{SPACE}», attendu describe, search ou get")
    except BadInput as e:
        print(f"{NAME}{SPACE}: demande refusée{SPACE}: {e}", file=stderr)
        return EXIT_BAD_INPUT
    except OSError as e:
        print(f"{NAME}{SPACE}: {e}", file=stderr)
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
            # Une vraie boutique déclare ici sa clé, par exemple
            # "env": [{"name": "MA_BOUTIQUE_API_KEY", "required": True}].
            "limits": {"max_results": MAX_LIMIT},
        },
    )


def search(stdin: TextIO, stdout: TextIO) -> None:
    criteria = read_json(stdin)
    if not isinstance(criteria, dict):
        raise BadInput("les critères doivent être un objet JSON")
    validate(criteria)
    limit = criteria.get("limit", 0)
    # C'est ici qu'un vrai connecteur appelle la boutique, en lui passant les critères qu'elle sait
    # filtrer elle-même, puis pagine jusqu'à limit. Le modèle filtre ses exemples en mémoire.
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
        raise BadInput("champ id vide")
    # C'est ici qu'un vrai connecteur lit l'annonce par son id. Il ne rend « introuvable » que si
    # la boutique dit que l'annonce n'existe plus : une erreur réseau sort avec le code 1.
    for listing in SAMPLES:
        if listing["id"] == listing_id:
            write_json(stdout, listing)
            return True
    return False


def is_int(v: object) -> bool:
    # bool est une sous-classe d'int en Python : true n'est pas un nombre pour le contrat.
    return type(v) is int


def validate(c: dict) -> None:
    """Refuse les critères déclarés dans describe qui sortent du contrat. Les autres clés sont
    ignorées, comme le veut le contrat."""
    query = c.get("query", "")
    if not isinstance(query, str) or len(query) > MAX_QUERY:
        raise BadInput(f"champ query{SPACE}: texte de {MAX_QUERY} caractères au plus attendu")
    for key in ("capacity_gb_min", "capacity_gb_max"):
        v = c.get(key, 0)
        if not is_int(v) or not 0 <= v <= MAX_CAPACITY_GB:
            raise BadInput(f"champ {key}{SPACE}: entier de 0 à {MAX_CAPACITY_GB} attendu")
    low, high = c.get("capacity_gb_min", 0), c.get("capacity_gb_max", 0)
    if high and low > high:
        raise BadInput(f"champ capacity_gb_min{SPACE}: {low} au-dessus de capacity_gb_max ({high})")
    conditions = c.get("conditions", [])
    if not isinstance(conditions, list) or any(x not in CONDITIONS for x in conditions):
        raise BadInput(f"champ conditions{SPACE}: liste parmi {', '.join(CONDITIONS)} attendue")
    price = c.get("max_price")
    if price is not None and not (
        isinstance(price, dict)
        and is_int(price.get("amount"))
        and 1 <= price["amount"] <= MAX_AMOUNT
        and isinstance(price.get("currency"), str)
        and re.fullmatch(r"[A-Z]{3}", price["currency"])
    ):
        raise BadInput(f"champ max_price{SPACE}: montant entier en centimes et devise ISO 4217 (EUR) attendus")
    limit = c.get("limit", 0)
    if not is_int(limit) or not 0 <= limit <= MAX_LIMIT:
        raise BadInput(f"champ limit{SPACE}: entier de 0 à {MAX_LIMIT} attendu")


def matches(listing: dict, c: dict) -> bool:
    """Applique les critères déclarés dans describe."""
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
    # Le prix maximum porte sur le prix seul, la livraison pouvant être inconnue ; une annonce dans
    # une autre devise est écartée plutôt que convertie.
    price, limit = listing["price"], c.get("max_price")
    if limit and (price["currency"] != limit["currency"] or price["amount"] > limit["amount"]):
        return False
    return True


def read_json(stdin: TextIO) -> object:
    """Lit un seul document JSON sur stdin ; une entrée illisible est une demande refusée."""
    try:
        raw = stdin.read(MAX_INPUT + 1)
    except UnicodeDecodeError:
        raise BadInput("entrée en UTF-8 invalide") from None
    if len(raw) > MAX_INPUT:
        raise BadInput(f"entrée de plus de {MAX_INPUT} caractères")
    try:
        return json.loads(raw)
    # ValueError couvre JSONDecodeError et l'entier de plus de 4300 chiffres ; RecursionError,
    # l'imbrication trop profonde. Sans eux, la trace Python sortirait avec le code 1.
    except (ValueError, RecursionError) as e:
        raise BadInput(f"JSON illisible sur stdin ({e})") from None


def write_json(stdout: TextIO, value: object) -> None:
    """Écrit value sur une seule ligne, en UTF-8 lisible plutôt qu'en échappements."""
    stdout.write(json.dumps(value, ensure_ascii=False, separators=(",", ":")) + "\n")


# Annonces d'exemple, les mêmes que celles du modèle Go : montants entiers en centimes, une
# livraison inconnue (None, écrit null), une annonce d'occasion.
SAMPLES = [
    {
        "id": "exemple-1",
        "title": 'Disque dur NAS Seagate IronWolf 8 To 3,5" SATA',
        "url": "https://boutique.example/annonces/exemple-1",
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
        "id": "exemple-2",
        "title": 'Disque dur NAS WD Red Plus 12 To 3,5" SATA',
        "url": "https://boutique.example/annonces/exemple-2",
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
        "id": "exemple-3",
        "title": 'Disque dur NAS Toshiba N300 16 To 3,5" SATA reconditionné',
        "url": "https://boutique.example/annonces/exemple-3",
        "price": {"amount": 31990, "currency": "EUR"},
        "shipping": {"amount": 990, "currency": "EUR"},
        "condition": "refurbished",
        "condition_text": "Reconditionné par le fabricant, garantie 2 ans",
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
    # Le contrat veut de l'UTF-8 sur stdin et stdout, quelle que soit la locale transmise (LANG).
    for stream in (sys.stdin, sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8")
    sys.exit(main(sys.argv[1:], sys.stdin, sys.stdout, sys.stderr))
