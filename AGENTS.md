# AGENTS.md

Guidance for AI agents working in this repository.

## Documents

- `docs/DESIGN.md` — product and behavior design. The source of truth for rules.
- `docs/rules/rules.py` — section 5 of the design as a small Python program.
- `docs/rules/check.py` — its checks: the worked example, the edge cases, and
  random histories.
- `docs/rules/compare.py` — writes random histories with their outcome.
  `internal/rules/compare_test.go` replays them, so `internal/rules` and
  `rules.py` change together.
- `docs/API.md` — wire types, `POST /api/ops` and the MCP tools. Go
  (`internal/tracker/types.go`) and TypeScript (`web/src/types.ts`) must match it.

## Layout

| Path | Contents |
| --- | --- |
| `main.go` | Entry point: config, database, sign-in, services, HTTP server, exchange rates, backups |
| `internal/config` | Environment configuration |
| `internal/date`, `internal/money` | Calendar dates, amounts and currencies |
| `internal/rules` | Section 5 of the design: billing dates, matching, estimates, price changes |
| `internal/store` | SQLite schema and migrations, rows, applied ops, exchange rates |
| `internal/rates` | Fetches exchange rates |
| `internal/tracker` | Service layer: one operation per tool, validation, texts, history and undo |
| `internal/mcp` | MCP tools over `internal/tracker`, mounted at `/mcp` |
| `internal/server` | HTTP routing, `/api` handlers, SPA serving |
| `web/src/data` | IndexedDB copy, requests, sign-out, month totals |
| `web/src/ui` | React screens |
| `web/public/sw.js` | Service worker (app shell only) |
| `e2e/` | Playwright tests, runner and mock OIDC provider |

## Commands

```sh
make web        # build the frontend into web/dist (embedded by the binary)
make test       # Go tests (including -race) and web tests
make lint       # golangci-lint
make test/e2e   # Playwright against the built server and mock OIDC provider
npm --prefix web test        # web unit tests (node --test, TypeScript via type stripping)
npm --prefix web run typecheck
COMPARE_RUNS=2000 COMPARE_SEED=7 go test ./internal/rules -run AgreesWithPython   # more random histories
```

The Go tests need `python3`. TypeScript test files import sources with explicit
`.ts` extensions and use only erasable syntax, so Node runs them directly. The
browser tests run on 28 December 2026, the day of the worked example.

## Rules

- This repository is public. Never add real prices, people, banks, accounts,
  card digits or mail content, also not in tests, screenshots or commit messages.
- `docs/DESIGN.md` wins when it and the code or `docs/rules` differ. Change the
  design first when a rule has to change.
- Amounts are integers in the currency's smallest unit. Dates are `YYYY-MM-DD`
  strings; never use JavaScript `Date` objects or Go `time.Time` for calendar
  dates.
- The server is the only place rules run. The PWA only adds up what the server
  sent.
- An operation is a method of `internal/tracker` listed in `operations.go`. The
  PWA and the MCP tools share it, with the same input and result.
- Logs contain IDs and counts, never names, amounts or accounts.
- The layout, tooling and workflows follow
  [Basket](https://github.com/zekihan/basket) unless the design says otherwise.
