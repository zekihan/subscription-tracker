#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
make web
mkdir -p e2e/.bin
# The figures in the tests are those of one day, the day of the worked example.
"${GO:-go}" build -ldflags "-X main.fixedTime=2026-12-28T09:00:00+03:00" -o e2e/.bin/subscription-tracker .
"${GO:-go}" build -o e2e/.bin/mockidp ./e2e/mockidp
npm --prefix e2e ci
npm --prefix e2e test -- "$@"
