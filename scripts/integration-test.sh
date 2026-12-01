#!/usr/bin/env bash
set -uo pipefail

root=$(git rev-parse --show-toplevel) || exit 1
cd "$root" || exit 1
# shellcheck source=scripts/project-tmp.sh
source "$root/scripts/project-tmp.sh"

project_root=$(project_tmp_resolve picoflux) || exit 1
project_tmp_init "$project_root" || exit 1

stop_pid() {
  local name="$1" pid="$2" deadline
  [[ "$pid" =~ ^[0-9]+$ ]] || return 0
  if ! kill -0 "$pid" 2>/dev/null; then return 0; fi
  kill -TERM "$pid" 2>/dev/null || true
  deadline=$((SECONDS + 10))
  while kill -0 "$pid" 2>/dev/null && (( SECONDS < deadline )); do sleep 0.25; done
  if kill -0 "$pid" 2>/dev/null; then
    echo "${name} did not stop within 10 seconds; sending SIGKILL" >&2
    kill -KILL "$pid" 2>/dev/null || true
  fi
  wait "$pid" 2>/dev/null || true
}

if [[ "${1:-}" == --cleanup ]]; then
  echo 'Integration cleanup is automatic in the owning process; refusing to signal processes from PID files'
  exit 0
fi

run_id=$(date -u +%Y%m%dT%H%M%S)-$$
run="$project_root/runs/integration/$run_id"
fixture_dir="$run/fixture"
profile_run="${PROFILE_RUN_DIR:-$project_root/runs/profiles/integration-$run_id}"
mkdir -p "$run" "$fixture_dir" "$profile_run"
export INTEGRATION_RUN_ID="$run_id"
export PROFILE_RUN_DIR="$profile_run"

app_pid=''
fixture_pid=''
rc=1

cleanup() {
  stop_pid picoflux "$app_pid"
  stop_pid fixture "$fixture_pid"
  cp "$run/picoflux.log" "$profile_run/integration-server.log" 2>/dev/null || true
  cp "$run/fixture.log" "$profile_run/fixture-server.log" 2>/dev/null || true
  rm -rf -- "$run"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

free_port() {
  python3 - <<'PY'
import socket
with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
    sock.bind(("127.0.0.1", 0))
    print(sock.getsockname()[1])
PY
}

app_port=$(free_port) || exit 1
fixture_port=$(free_port) || exit 1
while [[ "$fixture_port" == "$app_port" ]]; do fixture_port=$(free_port) || exit 1; done

app_url="http://127.0.0.1:$app_port"
fixture_url="http://127.0.0.1:$fixture_port"
feed_url="$fixture_url/feed.xml"
website_url="$fixture_url/"
{
  printf 'run_id=%s\napp_url=%s\nfixture_url=%s\n' "$run_id" "$app_url" "$fixture_url"
  git rev-parse HEAD
  go version
} > "$profile_run/integration-harness.txt"

cat > "$fixture_dir/index.html" <<EOF
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Picoflux integration fixture</title>
  <link rel="alternate" type="application/rss+xml" title="Miniflux Releases" href="$feed_url">
  <link rel="icon" type="image/svg+xml" href="$fixture_url/icon.svg">
</head>
<body><main><h1>Picoflux integration fixture</h1></main></body>
</html>
EOF

cat > "$fixture_dir/feed.xml" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>Miniflux</title>
    <link>$website_url</link>
    <description>Deterministic Picoflux API integration fixture.</description>
    <item>
      <guid isPermaLink="false">picoflux-test-entry-3</guid>
      <title>Picoflux fixture release 2.0.8</title>
      <link>$fixture_url/article-three.html</link>
      <pubDate>Wed, 15 Jan 2020 12:00:00 GMT</pubDate>
      <description>Newest fixture release entry.</description>
    </item>
    <item>
      <guid isPermaLink="false">picoflux-test-entry-2</guid>
      <title>Integration fixture entry two</title>
      <link>$fixture_url/article-two.html</link>
      <pubDate>Tue, 14 Jan 2020 12:00:00 GMT</pubDate>
      <description>Second fixture entry.</description>
    </item>
    <item>
      <guid isPermaLink="false">picoflux-test-entry-1</guid>
      <title>Integration fixture entry one</title>
      <link>$fixture_url/article-one.html</link>
      <pubDate>Mon, 13 Jan 2020 12:00:00 GMT</pubDate>
      <description>First fixture entry.</description>
    </item>
  </channel>
</rss>
EOF

cat > "$fixture_dir/article-one.html" <<EOF
<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Integration fixture entry one</title></head><body><article><h1>Integration fixture entry one</h1><p>Local fixture article.</p></article></body></html>
EOF
cat > "$fixture_dir/article-two.html" <<EOF
<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Integration fixture entry two</title></head><body><article><h1>Integration fixture entry two</h1><p>Local fixture article.</p></article></body></html>
EOF
cat > "$fixture_dir/article-three.html" <<EOF
<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Picoflux fixture release</title></head><body><article><h1>Picoflux fixture release</h1><p>Local fixture article.</p></article></body></html>
EOF
cat > "$fixture_dir/icon.svg" <<EOF
<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 32 32"><rect width="32" height="32" fill="white"/><path d="M5 7h22v4H5zm0 7h22v4H5zm0 7h14v4H5z" fill="black"/></svg>
EOF

python3 -m http.server "$fixture_port" --bind 127.0.0.1 --directory "$fixture_dir" >"$run/fixture.log" 2>&1 &
fixture_pid=$!
echo "$fixture_pid" > "$run/fixture.pid"

go build -o "$run/picoflux" main.go || exit 1
DATABASE_URL="$run/picoflux_test.db" \
BASE_URL="$app_url" \
LISTEN_ADDR="127.0.0.1:$app_port" \
ADMIN_USERNAME=admin \
ADMIN_PASSWORD=test123 \
CREATE_ADMIN=1 \
RUN_MIGRATIONS=1 \
LOG_LEVEL=debug \
FETCHER_ALLOW_PRIVATE_NETWORKS=1 \
INTEGRATION_ALLOW_PRIVATE_NETWORKS=1 \
"$run/picoflux" >"$run/picoflux.log" 2>&1 &
app_pid=$!
echo "$app_pid" > "$run/picoflux.pid"

wait_for_url() {
  local name="$1" url="$2" pid="$3" deadline=$((SECONDS + ${INTEGRATION_STARTUP_TIMEOUT:-90}))
  until curl --fail --silent --show-error --max-time 2 "$url" >/dev/null; do
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "$name exited before becoming ready" >&2
      return 1
    fi
    if (( SECONDS >= deadline )); then
      echo "$name did not become ready within ${INTEGRATION_STARTUP_TIMEOUT:-90} seconds" >&2
      return 1
    fi
    sleep 0.5
  done
}

wait_for_url fixture-server "$fixture_url/feed.xml" "$fixture_pid" || exit 1
wait_for_url picoflux "$app_url/healthcheck" "$app_pid" || exit 1

TEST_MINIFLUX_BASE_URL="$app_url" \
TEST_MINIFLUX_ADMIN_USERNAME=admin \
TEST_MINIFLUX_ADMIN_PASSWORD=test123 \
TEST_MINIFLUX_FEED_URL="$feed_url" \
TEST_MINIFLUX_FEED_TITLE=Miniflux \
TEST_MINIFLUX_SUBSCRIPTION_TITLE='Miniflux Releases' \
TEST_MINIFLUX_WEBSITE_URL="$website_url" \
TEST_PACKAGES=./internal/api scripts/test-profile.sh -v
rc=$?
exit "$rc"
