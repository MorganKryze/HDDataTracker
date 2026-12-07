# Security

HDDataTracker runs third party programs, the connectors, and treats their output as untrusted input.
A vulnerability in the core, or a connector that behaves in a hostile way, is reported in private, never in a public issue.

## Report

Through GitHub's private reporting: the repository's **Security** tab, then **Report a vulnerability** ([direct link](https://github.com/MorganKryze/HDDataTracker/security/advisories/new)).

The report says, as far as possible:

- the version or commit concerned (`hddatatracker version`);
- what happens and what should happen;
- how to reproduce it: a minimal connector, a listing line, criteria.

The answer comes in the private advisory the report opens. The fix and the public advisory are prepared there together, crediting the reporter if they wish.

## What counts as a vulnerability

- A listing that passes validation although the [contract](docs/contract.md) refuses it: invisible character, non https address, amount out of bounds.
- A connector that exceeds a bound without being stopped: timeout, output size, processes that survive the stop.
- An environment variable passed to a connector that did not declare it, or the value of a key written anywhere.
- A connector listed in [`hub/index.json`](hub/index.json) that collects data, runs something other than its search or lies about what it does. Its entry is removed from the hub as soon as the report is confirmed.

## What does not

Secret isolation stops at the current user: a process started by the same user can read its parent's environment. The contract says so, in "Environment passed on": the minimal environment keeps a clumsy connector from receiving a key not meant for it, it does not stop a hostile connector. Only install connectors whose code you have read.

## Supported versions

Only the `main` branch receives security fixes while no version is released.
