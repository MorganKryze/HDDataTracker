# Contributing

Thanks for coming by. HDDataTracker is a small project: an issue before a large pull request saves wasted work.
For a new shop, the connector usually lives in its own repository, and this repository receives its entry in the hub; the eBay connector, the first one, lives here (see [Writing a connector](docs/connectors.md)).

## Build and test

You need Go 1.27, `make` and `python3` 3.11 or later.

```sh
make build            # bin/hddatatracker and bin/ebay
make lint             # go vet and gofmt
make test             # Go tests, then the Python template tests
make check-templates  # both templates against the contract
make vuln             # govulncheck
```

The CI runs these same targets on every pull request. The tests run without network or key.

## Write the change

- **English everywhere.** Messages, comments, documentation, errors shown to the user, test names and commits are in English; files, packages, functions, JSON keys and options too.
- **Plain typography**: no space before `:` `;` `?` `!`, never an em dash or an en dash.
- **No emoji**, not in the code, the documentation or the commits.
- **Comments say why**, not what the code does.
- **A visible change updates its documentation** in the same pull request. A contract change also changes the contract's version and document: a minor version only adds optional fields.

## Commits and pull requests

Commits follow Conventional Commits: type and scope, then a subject in the imperative, lower case, without a final period, 72 characters at most.

```text
fix(cli): refuse null criteria and explain them
docs(templates): say that the check stops at the first error
```

A pull request stays small and says, in a few lines, what changes for the user and how it is proven.

## Report a problem

- A bug: an [issue](https://github.com/MorganKryze/HDDataTracker/issues/new/choose), with the command run, the output you got and the one you expected.
- A vulnerability, or a connector that behaves in a hostile way: never in a public issue, see [SECURITY.md](SECURITY.md).
