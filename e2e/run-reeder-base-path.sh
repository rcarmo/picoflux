#!/usr/bin/env bash
set -euo pipefail
root=$(git rev-parse --show-toplevel)
cd "$root"
source scripts/project-tmp.sh
project_root=$(project_tmp_resolve picoflux)
project_tmp_init "$project_root"
run="$project_root/runs/e2e/base-path-$(date -u +%Y%m%dT%H%M%S)-$$"
mkdir -p "$run"
binary="$run/picoflux"
db="$run/picoflux.db"
app_pid=""; fixture_pid=""
cleanup() {
  [[ -n "$app_pid" ]] && kill "$app_pid" 2>/dev/null || true
  [[ -n "$fixture_pid" ]] && kill "$fixture_pid" 2>/dev/null || true
  [[ -n "$app_pid" ]] && wait "$app_pid" 2>/dev/null || true
  [[ -n "$fixture_pid" ]] && wait "$fixture_pid" 2>/dev/null || true
}
trap cleanup EXIT INT TERM
CGO_ENABLED=0 go build -buildmode=exe -o "$binary" .
BASE_URL=http://127.0.0.1:8095/reader-app DATABASE_URL="$db" LISTEN_ADDR=127.0.0.1:8095 RUN_MIGRATIONS=1 CREATE_ADMIN=1 ADMIN_USERNAME=admin ADMIN_PASSWORD=test123 FETCHER_ALLOW_PRIVATE_NETWORKS=1 LOG_LEVEL=error "$binary" >"$run/app.log" 2>&1 & app_pid=$!
(cd e2e && node fixture-server.mjs) >"$run/fixture.log" 2>&1 & fixture_pid=$!
for _ in $(seq 1 200); do
  if ! kill -0 "$app_pid" 2>/dev/null || ! kill -0 "$fixture_pid" 2>/dev/null; then exit 1; fi
  if curl -fsS http://127.0.0.1:8095/reader-app/ >/dev/null 2>&1 && curl -fsS http://127.0.0.1:8096/fixtures/main.xml >/dev/null 2>&1; then
    break
  fi
  sleep .2
done
cd e2e
PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-/ms-playwright}" PLAYWRIGHT_OUTPUT_DIR="$run/artifacts" REEDER_BASE_PATH_TEST=1 bun run test -- --workers=1 tests/reeder-base-path.spec.ts tests/reeder-scroll-loading.spec.ts
printf 'Reeder BASE_URL artifacts: %s\n' "$run"
