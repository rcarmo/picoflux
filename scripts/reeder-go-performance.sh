#!/usr/bin/env bash
set -euo pipefail
root=$(git rev-parse --show-toplevel)
cd "$root"
source scripts/project-tmp.sh
project_root=$(project_tmp_resolve picoflux)
project_tmp_init "$project_root"
run="${REEDER_GO_PERF_RUN_DIR:-$project_root/runs/performance/go-$(date -u +%Y%m%dT%H%M%S)-$$}"
mkdir -p "$run"
export PROJECT_TMP_ROOT="$project_root"
export PROFILE_RUN_DIR="$run/profiles"
export TEST_PACKAGES='./internal/storage ./internal/ui'
export MEMPROFILE_RATE=4096
# Every acceptance sample uses the same CPU and heap profiling settings. These
# medians intentionally include the fixed profiler overhead, so future gate
# runs remain comparable to the documented versioned baseline.
PROFILE_RUN_DIR="$run/profiles" scripts/test-profile.sh \
  -run='^$' \
  -bench='^BenchmarkReeder(PrefixAll|PrefixUnread|SourcesWarm|ListPaneRoute)$' \
  -benchmem -benchtime="${REEDER_GO_BENCHTIME:-300ms}" -count=5 -cpu=2 \
  2>&1 | tee "$run/bench.log"
node e2e/reeder-go-performance-check.mjs "$run/bench.log"
printf 'Reeder Go performance artifacts: %s\n' "$run"
