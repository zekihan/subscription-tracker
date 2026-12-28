# AGENTS.md

Guidance for AI agents working in this repository.

## Documents

- `docs/DESIGN.md` — product and behavior design. The source of truth for rules.
- `docs/rules/rules.py` — section 5 of the design as a small Python program.
- `docs/rules/check.py` — its checks: the worked example, the edge cases, and
  random histories. They are the first test fixtures for the Go implementation.

## Rules

- This repository is public. Never add real prices, people, banks, accounts,
  card digits or mail content, also not in tests, screenshots or commit messages.
- `docs/DESIGN.md` wins when it and the code or `docs/rules` differ. Change the
  design first when a rule has to change.
- Amounts are integers in the currency's smallest unit. Dates are `YYYY-MM-DD`
  strings; never use JavaScript `Date` objects or Go `time.Time` for calendar
  dates.
- The server is the only place rules run.
- The layout, tooling and workflows follow
  [Basket](https://github.com/zekihan/basket) unless the design says otherwise.
