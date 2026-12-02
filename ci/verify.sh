#!/usr/bin/env bash
# kiff-verify's run of this commit: the same commands as test.yml's `test` job, for each app of its matrix, and
# nothing else. It needs the Postgres the build starts (KIFF_TEST_POSTGRES_URL); the build holds no secret.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${KIFF_TEST_POSTGRES_URL:?the build's own Postgres, as test.yml's service gives it}"
for app in contract api gateway web; do
  echo "== $app"
  (
    cd "$app"
    go vet ./...
    # The matrix's own test line, which runs without the database, as in test.yml.
    case "$app" in
      contract|gateway) env -u KIFF_TEST_POSTGRES_URL go test -race -timeout 120s ./... ;;
      *) env -u KIFF_TEST_POSTGRES_URL go test -timeout 120s ./... ;;
    esac
    go test -race -count=1 -timeout 600s ./...
    if [ "$app" = api ]; then KIFF_E2E=1 go test -count=1 -timeout 600s ./internal/e2e; fi
  )
done
echo "verified: $(git rev-parse HEAD)"
