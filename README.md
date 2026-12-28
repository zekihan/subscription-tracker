# Subscription Tracker

A personal app for the things one person pays for on repeat, such as streaming
services, cloud bills and domains. It shows what they really cost in each
month, what they cost per month on average with the yearly ones spread out, and
what will be charged next.

It is a PWA served by a single Go server, signs in with OIDC, and offers
everything it can do to Claude and ChatGPT through an MCP endpoint.

![Home, costs, one subscription and history, with made-up figures](docs/screens.png)

- [docs/DESIGN.md](docs/DESIGN.md) says what the app does and how it counts.
- [docs/API.md](docs/API.md) has the wire types and the MCP tools.
- [docs/rules](docs/rules) is a runnable version of the billing rules. Run
  `python3 docs/rules/check.py` to check every figure in the design.

## Run

```sh
make dev    # build the frontend and run the server on :8080
```

The image is `ghcr.io/zekihan/subscription-tracker`. It runs as user 25120 and
sets `DB_PATH=/data/subscription-tracker.db` and `BACKUP_DIR=/data/backups`.
For local HTTP development without TLS, set `COOKIE_INSECURE=true`.

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `PUBLIC_URL` | required | External origin; the OIDC callback is `<PUBLIC_URL>/auth/callback` |
| `OIDC_ISSUER` | required | Provider issuer URL |
| `OIDC_CLIENT_ID` | required | PWA client |
| `OIDC_CLIENT_SECRET` | empty | If the client is confidential |
| `OWNER_SUBJECT` | required | `sub` of the only identity allowed in |
| `MCP_CLIENT_ID` | empty | Comma-separated clients whose access tokens may call `/mcp`; MCP is disabled when empty |
| `MCP_AUDIENCE` | `PUBLIC_URL` + `/mcp` | Required `aud` of MCP tokens |
| `TIME_ZONE` | `Europe/Istanbul` | Decides which date is today |
| `EXCHANGE_RATES_URL` | `https://api.frankfurter.dev/v2` | Frankfurter API, version 2 |
| `LISTEN_ADDR` | `:8080` | HTTP listener |
| `METRICS_ADDR` | `:9090` | Internal `/metrics`; empty disables |
| `DB_PATH` | `./subscription-tracker.db` | SQLite database |
| `BACKUP_DIR` | empty | `VACUUM INTO` target; disabled when empty |
| `BACKUP_INTERVAL` | `6h` | |
| `BACKUP_KEEP` | `28` | |
| `LOG_LEVEL` | `INFO` | |
| `COOKIE_INSECURE` | `false` | Local HTTP development only |

In the history, a change made with a client whose ID ends in `-mcp` is by
Claude, and one with `-chatgpt` by ChatGPT.

The server asks `EXCHANGE_RATES_URL` for exchange rates and sends nothing but
currency codes and dates. `subscription_tracker_exchange_rate_age_seconds` is
the age of the newest one.

## Development

```sh
make web        # build the frontend
make test       # Go and web tests
make lint       # golangci-lint
make test/e2e   # Playwright against the built server and a mock OIDC provider
python3 docs/rules/check.py   # the rules against the design
```

Licensed under the [AGPL-3.0](LICENSE).
