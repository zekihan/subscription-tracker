# Subscription Tracker

A personal app for the things one person pays for on repeat, such as streaming
services, cloud bills and domains. It shows what they really cost in each
month, what they cost per month on average with the yearly ones spread out, and
what will be charged next.

It is a PWA served by a single Go server, signs in with OIDC, and offers
everything it can do to Claude and ChatGPT through an MCP endpoint.

Status: being built. This repository holds the design and no code yet.

- [docs/DESIGN.md](docs/DESIGN.md) says what the app does and how it counts.
- [docs/rules](docs/rules) is a runnable version of the billing rules. Run
  `python3 docs/rules/check.py` to check every figure in the design.

Licensed under the [AGPL-3.0](LICENSE).
