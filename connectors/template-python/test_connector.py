"""Tests of the Python connector template, without network: `python3 -m unittest` in this folder."""

import io
import json
import os
import subprocess
import sys
import unittest

import connector

HERE = os.path.dirname(os.path.abspath(__file__))

# Fields a listing always carries, with the expected type.
REQUIRED = {"id": str, "title": str, "url": str, "price": dict, "condition": str}
CONDITIONS = {"new", "refurbished", "used", "unknown"}


def call(op, data=""):
    """Run an operation as the core would and return the code, stdout and stderr."""
    stdout, stderr = io.StringIO(), io.StringIO()
    code = connector.main([op], io.StringIO(data), stdout, stderr)
    return code, stdout.getvalue(), stderr.getvalue()


def is_int(v):
    # bool is a subclass of int: true is not an amount.
    return type(v) is int


def check_money(test, field, m):
    test.assertIsInstance(m, dict, field)
    test.assertTrue(is_int(m.get("amount")), f"{field}.amount not an integer: {m!r}")
    test.assertRegex(m.get("currency", ""), r"^[A-Z]{3}$", field)


class TemplateTest(unittest.TestCase):
    def search(self, criteria):
        """Run a search, check each line and return the listings."""
        code, out, err = call("search", criteria)
        self.assertEqual(code, 0, f"search {criteria}: stderr {err!r}")
        listings = []
        for n, line in enumerate(out.splitlines(), 1):
            listing = json.loads(line)
            self.assertIsInstance(listing, dict, f"line {n}")
            listings.append(listing)
        self.assertTrue(out == "" or out.endswith("\n"), "the last line must end with a newline")
        return listings

    def ids(self, criteria):
        return [listing["id"] for listing in self.search(criteria)]

    def test_describe_declares_contract_1(self):
        code, out, err = call("describe")
        self.assertEqual(code, 0, err)
        self.assertEqual(out.count("\n"), 1, "describe fits on one line")
        d = json.loads(out)
        self.assertRegex(d["contract"], r"^1\.[0-9]+$")
        self.assertEqual(d["name"], "template-python")
        self.assertTrue(d["version"].strip())
        self.assertTrue(d["shop"].strip())
        self.assertEqual(
            d["criteria"],
            ["query", "capacity_gb_min", "capacity_gb_max", "conditions", "max_price", "limit"],
        )
        self.assertFalse(any(e.get("required") for e in d.get("env", [])), "the template requires no variable")

    def test_search_lines_have_required_fields_and_integer_amounts(self):
        listings = self.search("{}")
        self.assertEqual([item["id"] for item in listings], ["example-1", "example-2", "example-3"])
        for item in listings:
            for field, kind in REQUIRED.items():
                self.assertIsInstance(item.get(field), kind, f"{item.get('id')}: field {field}")
            self.assertTrue(item["url"].startswith("https://"), item["url"])
            self.assertIn(item["condition"], CONDITIONS)
            check_money(self, "price", item["price"])
            self.assertGreaterEqual(item["price"]["amount"], 1)
            # Shipping is always present: null means unknown, unlike 0.
            self.assertIn("shipping", item)
            if item["shipping"] is not None:
                check_money(self, "shipping", item["shipping"])
            if "capacity_gb" in item:
                self.assertTrue(is_int(item["capacity_gb"]), item["capacity_gb"])
        self.assertTrue(any(item["shipping"] is None for item in listings), "one unknown shipping among the samples")
        self.assertTrue(any(item["condition"] == "used" for item in listings), "one used drive among the samples")
        # The criteria `connector check` sends by default must find listings.
        self.assertTrue(self.search('{"query":"NAS hard drive","ship_to":"FR","limit":5}'))

    def test_search_lines_keep_non_ascii_text(self):
        _, out, _ = call("search", '{"query":"toshiba"}')
        self.assertIn("3.5″ SATA", out)
        self.assertNotIn("\\u", out)

    def test_search_applies_criteria(self):
        # example-1 used IronWolf 8TB at 159.00 EUR, example-2 new WD Red 12TB at 239.90 EUR,
        # example-3 refurbished Toshiba 16TB at 319.90 EUR. Bounds are inclusive.
        cases = [
            ('{"query":"ironwolf"}', ["example-1"]),
            ('{"query":"IronWolf 8"}', ["example-1"]),
            # Every word must be in the title: one word present is not enough.
            ('{"query":"ironwolf toshiba"}', []),
            ('{"capacity_gb_min":12000}', ["example-2", "example-3"]),
            ('{"capacity_gb_max":12000}', ["example-1", "example-2"]),
            ('{"capacity_gb_min":12000,"capacity_gb_max":12000}', ["example-2"]),
            ('{"conditions":["used"]}', ["example-1"]),
            ('{"conditions":["new","refurbished"]}', ["example-2", "example-3"]),
            ('{"max_price":{"amount":15900,"currency":"EUR"}}', ["example-1"]),
            ('{"max_price":{"amount":15899,"currency":"EUR"}}', []),
            ('{"max_price":{"amount":23990,"currency":"EUR"}}', ["example-1", "example-2"]),
            ('{"max_price":{"amount":20000,"currency":"USD"}}', []),
            ('{"limit":1}', ["example-1"]),
            ('{"limit":2}', ["example-1", "example-2"]),
            # The limit counts the listings written, not the ones the criteria exclude.
            ('{"capacity_gb_min":12000,"limit":1}', ["example-2"]),
            # An unknown key is ignored, as the contract requires.
            ('{"brands":["WD"],"ship_to":"FR","future":true}', ["example-1", "example-2", "example-3"]),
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
        self.assertIn("not found", err)

    def test_bad_input_exits_2(self):
        cases = [
            ("unknown operation", "delete", "{}", "unknown operation"),
            ("search not JSON", "search", "not json", "unreadable JSON"),
            ("get not JSON", "get", '{"id":', "unreadable JSON"),
            # Python refuses to convert an integer of more than 4300 digits (ValueError) and to
            # descend into a JSON nested too deep (RecursionError): two unreadable inputs.
            ("integer too long", "search", '{"limit":' + "9" * 5000 + "}", "unreadable JSON"),
            ("nesting too deep", "search", "[" * 200_000, "unreadable JSON"),
            ("criteria not an object", "search", "[]", "JSON object"),
            ("limit out of bounds", "search", '{"limit":5000}', "limit"),
            ("negative limit", "search", '{"limit":-1}', "limit"),
            ("boolean limit", "search", '{"limit":true}', "limit"),
            ("decimal limit", "search", '{"limit":2.5}', "limit"),
            ("query not text", "search", '{"query":12}', "query"),
            ("query too long", "search", json.dumps({"query": "a" * (connector.MAX_QUERY + 1)}), "query"),
            ("negative capacity", "search", '{"capacity_gb_min":-1}', "capacity_gb_min"),
            ("capacity out of bounds", "search", '{"capacity_gb_max":1000001}', "capacity_gb_max"),
            ("boolean capacity", "search", '{"capacity_gb_min":true}', "capacity_gb_min"),
            ("capacities reversed", "search", '{"capacity_gb_min":16000,"capacity_gb_max":8000}', "capacity_gb_min"),
            ("unknown condition", "search", '{"conditions":["broken"]}', "conditions"),
            ("condition not a list", "search", '{"conditions":"used"}', "conditions"),
            ("condition as empty text", "search", '{"conditions":""}', "conditions"),
            ("decimal price", "search", '{"max_price":{"amount":159.0,"currency":"EUR"}}', "max_price"),
            ("zero price", "search", '{"max_price":{"amount":0,"currency":"EUR"}}', "max_price"),
            ("price out of bounds", "search", '{"max_price":{"amount":1000000001,"currency":"EUR"}}', "max_price"),
            ("unreadable currency", "search", '{"max_price":{"amount":15900,"currency":"euro"}}', "max_price"),
            ("get without id", "get", "{}", "field id: empty"),
            ("get with a non text id", "get", '{"id":1}', "field id: empty"),
            ("get with an empty id", "get", '{"id":""}', "field id: empty"),
            ("get not an object", "get", "[1]", "field id: empty"),
            ("input too long", "search", " " * (connector.MAX_INPUT + 1), "input of more than"),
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
        # The core passes LANG on: a locale that is not UTF-8 must not change the output.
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
        self.assertIn("3.5″ SATA", done.stdout.decode("utf-8"))
        done = subprocess.run(
            [sys.executable, "connector.py", "get"], cwd=HERE, input=b'{"id":"absent"}', capture_output=True, timeout=30
        )
        self.assertEqual(done.returncode, 3)
        self.assertEqual(done.stdout, b"")
        done = subprocess.run(
            [sys.executable, "connector.py", "search"], cwd=HERE, input=b'{"query":"\xff"}', capture_output=True, timeout=30
        )
        self.assertEqual(done.returncode, 2, done.stderr)
        self.assertIn("invalid UTF-8", done.stderr.decode("utf-8"))

    def test_is_executable_with_python_shebang(self):
        path = os.path.join(HERE, "connector.py")
        self.assertTrue(os.access(path, os.X_OK), "connector.py must be executable")
        with open(path, encoding="utf-8") as f:
            self.assertEqual(f.readline(), "#!/usr/bin/env python3\n")


if __name__ == "__main__":
    unittest.main()
