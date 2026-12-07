"""Tests du modèle de connecteur Python, sans réseau : `python3 -m unittest` dans ce dossier."""

import io
import json
import os
import subprocess
import sys
import unittest

import connector

HERE = os.path.dirname(os.path.abspath(__file__))

# Champs qu'une annonce porte toujours, avec le type attendu.
REQUIRED = {"id": str, "title": str, "url": str, "price": dict, "condition": str}
CONDITIONS = {"new", "refurbished", "used", "unknown"}


def call(op, data=""):
    """Lance une opération comme le ferait le cœur et rend le code, stdout et stderr."""
    stdout, stderr = io.StringIO(), io.StringIO()
    code = connector.main([op], io.StringIO(data), stdout, stderr)
    return code, stdout.getvalue(), stderr.getvalue()


def is_int(v):
    # bool est une sous-classe d'int : true n'est pas un montant.
    return type(v) is int


def check_money(test, field, m):
    test.assertIsInstance(m, dict, field)
    test.assertTrue(is_int(m.get("amount")), f"{field}.amount non entier : {m!r}")
    test.assertRegex(m.get("currency", ""), r"^[A-Z]{3}$", field)


class TemplateTest(unittest.TestCase):
    def search(self, criteria):
        """Lance une recherche, vérifie chaque ligne et rend les annonces."""
        code, out, err = call("search", criteria)
        self.assertEqual(code, 0, f"search {criteria} : stderr {err!r}")
        listings = []
        for n, line in enumerate(out.splitlines(), 1):
            listing = json.loads(line)
            self.assertIsInstance(listing, dict, f"ligne {n}")
            listings.append(listing)
        self.assertTrue(out == "" or out.endswith("\n"), "la dernière ligne doit finir par un saut de ligne")
        return listings

    def ids(self, criteria):
        return [listing["id"] for listing in self.search(criteria)]

    def test_describe_declares_contract_1(self):
        code, out, err = call("describe")
        self.assertEqual(code, 0, err)
        self.assertEqual(out.count("\n"), 1, "describe tient sur une ligne")
        d = json.loads(out)
        self.assertRegex(d["contract"], r"^1\.[0-9]+$")
        self.assertEqual(d["name"], "template-python")
        self.assertTrue(d["version"].strip())
        self.assertTrue(d["shop"].strip())
        self.assertEqual(
            d["criteria"],
            ["query", "capacity_gb_min", "capacity_gb_max", "conditions", "max_price", "limit"],
        )
        self.assertFalse(any(e.get("required") for e in d.get("env", [])), "le modèle n'exige aucune variable")

    def test_search_lines_have_required_fields_and_integer_amounts(self):
        listings = self.search("{}")
        self.assertEqual([item["id"] for item in listings], ["exemple-1", "exemple-2", "exemple-3"])
        for item in listings:
            for field, kind in REQUIRED.items():
                self.assertIsInstance(item.get(field), kind, f"{item.get('id')} : champ {field}")
            self.assertTrue(item["url"].startswith("https://"), item["url"])
            self.assertIn(item["condition"], CONDITIONS)
            check_money(self, "price", item["price"])
            self.assertGreaterEqual(item["price"]["amount"], 1)
            # La livraison est toujours présente : null veut dire inconnue, distincte de 0.
            self.assertIn("shipping", item)
            if item["shipping"] is not None:
                check_money(self, "shipping", item["shipping"])
            if "capacity_gb" in item:
                self.assertTrue(is_int(item["capacity_gb"]), item["capacity_gb"])
        self.assertTrue(any(item["shipping"] is None for item in listings), "une livraison inconnue en exemple")
        self.assertTrue(any(item["condition"] == "used" for item in listings), "une occasion en exemple")
        # Les critères que `connector check` envoie par défaut doivent trouver des annonces.
        self.assertTrue(self.search('{"query":"disque dur NAS","ship_to":"FR","limit":5}'))

    def test_search_lines_keep_non_ascii_text(self):
        _, out, _ = call("search", '{"query":"toshiba"}')
        self.assertIn("reconditionné", out)
        self.assertNotIn("\\u", out)

    def test_search_applies_criteria(self):
        # exemple-1 IronWolf 8 To d'occasion à 159,00 EUR, exemple-2 WD Red 12 To neuf à 239,90 EUR,
        # exemple-3 Toshiba 16 To reconditionné à 319,90 EUR. Les bornes sont incluses.
        cases = [
            ('{"query":"ironwolf"}', ["exemple-1"]),
            ('{"query":"IronWolf 8"}', ["exemple-1"]),
            # Chaque mot doit figurer dans le titre : un mot présent ne suffit pas.
            ('{"query":"ironwolf toshiba"}', []),
            ('{"capacity_gb_min":12000}', ["exemple-2", "exemple-3"]),
            ('{"capacity_gb_max":12000}', ["exemple-1", "exemple-2"]),
            ('{"capacity_gb_min":12000,"capacity_gb_max":12000}', ["exemple-2"]),
            ('{"conditions":["used"]}', ["exemple-1"]),
            ('{"conditions":["new","refurbished"]}', ["exemple-2", "exemple-3"]),
            ('{"max_price":{"amount":15900,"currency":"EUR"}}', ["exemple-1"]),
            ('{"max_price":{"amount":15899,"currency":"EUR"}}', []),
            ('{"max_price":{"amount":23990,"currency":"EUR"}}', ["exemple-1", "exemple-2"]),
            ('{"max_price":{"amount":20000,"currency":"USD"}}', []),
            ('{"limit":1}', ["exemple-1"]),
            ('{"limit":2}', ["exemple-1", "exemple-2"]),
            # La limite compte les annonces écrites, pas celles que les critères écartent.
            ('{"capacity_gb_min":12000,"limit":1}', ["exemple-2"]),
            # Une clé inconnue est ignorée, comme le veut le contrat.
            ('{"brands":["WD"],"ship_to":"FR","future":true}', ["exemple-1", "exemple-2", "exemple-3"]),
        ]
        for criteria, want in cases:
            with self.subTest(criteria=criteria):
                self.assertEqual(self.ids(criteria), want)

    def test_get_returns_the_listing_search_wrote(self):
        for want in self.search("{}"):
            code, out, err = call("get", json.dumps({"id": want["id"]}))
            self.assertEqual(code, 0, err)
            self.assertEqual(out.count("\n"), 1)
            self.assertEqual(json.loads(out), want)

    def test_get_unknown_id_exits_3(self):
        code, out, err = call("get", '{"id":"absent"}')
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn("introuvable", err)

    def test_bad_input_exits_2(self):
        cases = [
            ("opération inconnue", "delete", "{}", "opération inconnue"),
            ("recherche non JSON", "search", "pas du json", "JSON illisible"),
            ("lecture non JSON", "get", '{"id":', "JSON illisible"),
            # Python refuse de convertir un entier de plus de 4300 chiffres (ValueError) et de
            # descendre dans un JSON trop imbriqué (RecursionError) : deux entrées illisibles.
            ("entier trop long", "search", '{"limit":' + "9" * 5000 + "}", "JSON illisible"),
            ("imbrication trop profonde", "search", "[" * 200_000, "JSON illisible"),
            ("critères hors objet", "search", "[]", "objet JSON"),
            ("limite hors bornes", "search", '{"limit":5000}', "limit"),
            ("limite négative", "search", '{"limit":-1}', "limit"),
            ("limite booléenne", "search", '{"limit":true}', "limit"),
            ("limite décimale", "search", '{"limit":2.5}', "limit"),
            ("requête non texte", "search", '{"query":12}', "query"),
            ("requête trop longue", "search", json.dumps({"query": "a" * (connector.MAX_QUERY + 1)}), "query"),
            ("capacité négative", "search", '{"capacity_gb_min":-1}', "capacity_gb_min"),
            ("capacité hors bornes", "search", '{"capacity_gb_max":1000001}', "capacity_gb_max"),
            ("capacité booléenne", "search", '{"capacity_gb_min":true}', "capacity_gb_min"),
            ("capacités inversées", "search", '{"capacity_gb_min":16000,"capacity_gb_max":8000}', "capacity_gb_min"),
            ("état inconnu", "search", '{"conditions":["broken"]}', "conditions"),
            ("état hors liste", "search", '{"conditions":"used"}', "conditions"),
            ("état en texte vide", "search", '{"conditions":""}', "conditions"),
            ("prix décimal", "search", '{"max_price":{"amount":159.0,"currency":"EUR"}}', "max_price"),
            ("prix nul", "search", '{"max_price":{"amount":0,"currency":"EUR"}}', "max_price"),
            ("prix hors bornes", "search", '{"max_price":{"amount":1000000001,"currency":"EUR"}}', "max_price"),
            ("devise illisible", "search", '{"max_price":{"amount":15900,"currency":"euro"}}', "max_price"),
            ("lecture sans id", "get", "{}", "champ id vide"),
            ("lecture avec id non texte", "get", '{"id":1}', "champ id vide"),
            ("lecture avec id vide", "get", '{"id":""}', "champ id vide"),
            ("lecture hors objet", "get", "[1]", "champ id vide"),
            ("entrée trop longue", "search", " " * (connector.MAX_INPUT + 1), "entrée de plus de"),
        ]
        for name, op, data, message in cases:
            with self.subTest(name):
                code, out, err = call(op, data)
                self.assertEqual(code, 2)
                self.assertEqual(out, "")
                self.assertIn(message, err)
        stdout, stderr = io.StringIO(), io.StringIO()
        self.assertEqual(connector.main([], io.StringIO(""), stdout, stderr), 2)
        self.assertIn("usage", stderr.getvalue())

    def test_runs_as_a_program(self):
        done = subprocess.run(
            [sys.executable, "connector.py", "describe"], cwd=HERE, capture_output=True, timeout=30
        )
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(json.loads(done.stdout)["name"], "template-python")
        # Le cœur transmet LANG : une locale qui n'est pas en UTF-8 ne doit pas changer la sortie.
        env = dict(os.environ, PYTHONIOENCODING="latin-1")
        done = subprocess.run(
            [sys.executable, "connector.py", "search"],
            cwd=HERE,
            input='{"query":"toshiba"}'.encode(),
            capture_output=True,
            env=env,
            timeout=30,
        )
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("reconditionné", done.stdout.decode("utf-8"))
        done = subprocess.run(
            [sys.executable, "connector.py", "get"], cwd=HERE, input=b'{"id":"absent"}', capture_output=True, timeout=30
        )
        self.assertEqual(done.returncode, 3)
        self.assertEqual(done.stdout, b"")
        done = subprocess.run(
            [sys.executable, "connector.py", "search"], cwd=HERE, input=b'{"query":"\xff"}', capture_output=True, timeout=30
        )
        self.assertEqual(done.returncode, 2, done.stderr)
        self.assertIn("UTF-8 invalide", done.stderr.decode("utf-8"))

    def test_is_executable_with_python_shebang(self):
        path = os.path.join(HERE, "connector.py")
        self.assertTrue(os.access(path, os.X_OK), "connector.py doit être exécutable")
        with open(path, encoding="utf-8") as f:
            self.assertEqual(f.readline(), "#!/usr/bin/env python3\n")


if __name__ == "__main__":
    unittest.main()
