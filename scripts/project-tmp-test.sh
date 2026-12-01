#!/usr/bin/env bash
set -euo pipefail

root=$(git rev-parse --show-toplevel)
cd "$root"
# shellcheck source=scripts/project-tmp.sh
source "$root/scripts/project-tmp.sh"

scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
mkdir -p "$scratch/space root" "$scratch/owned" "$scratch/windows runner"

fail() { echo "FAIL: $*" >&2; exit 1; }
expect_reject() {
  local label="$1"
  shift
  if "$@" >/dev/null 2>&1; then fail "$label unexpectedly succeeded"; fi
}

(
  export PROJECT=picoflux PROJECT_TMP_BASE="$scratch/space root"
  unset PROJECT_TMP_ROOT || true
  root_path=$(project_tmp_resolve picoflux)
  [[ "$root_path" == "$scratch/space root/picoflux" ]] || fail 'absolute paths containing spaces were changed'
) || fail 'absolute path with spaces was rejected'

ln -s "$scratch/owned" "$scratch/link"
(
  unset RUNNER_TEMP CI GITHUB_ACTIONS GITLAB_CI TF_BUILD CIRCLECI || true
  export PROJECT_TMP_BASE="$scratch/link" PROJECT_ORIGINAL_TMPDIR=''
  expect_reject 'symlink override' project_tmp_resolve picoflux
)
(
  unset RUNNER_TEMP CI GITHUB_ACTIONS GITLAB_CI TF_BUILD CIRCLECI || true
  export PROJECT_TMP_BASE="relative/path" PROJECT_ORIGINAL_TMPDIR=''
  expect_reject 'relative override' project_tmp_resolve picoflux
)

fake_bin="$scratch/bin"
mkdir -p "$fake_bin"
cat > "$fake_bin/cygpath" <<EOF
#!/usr/bin/env bash
printf '%s\n' '$scratch/windows runner'
EOF
chmod +x "$fake_bin/cygpath"
(
  export PATH="$fake_bin:$PATH" CI=true RUNNER_TEMP='D:\a\_temp' PROJECT_ORIGINAL_TMPDIR=''
  unset PROJECT_TMP_BASE PROJECT_TMP_ROOT || true
  root_path=$(project_tmp_resolve picoflux)
  [[ "$root_path" == "$scratch/windows runner/picoflux" ]] || fail 'native Windows RUNNER_TEMP was not normalised before validation'
) || fail 'native Windows RUNNER_TEMP fallback failed'

(
  unset PROJECT_TMP_BASE PROJECT_TMP_ROOT RUNNER_TEMP CI GITHUB_ACTIONS GITLAB_CI TF_BUILD CIRCLECI || true
  export PROJECT_ORIGINAL_TMPDIR=''
  root_path=$(project_tmp_resolve picoflux "$scratch/missing-parent/missing-workspace")
  [[ "$root_path" == /tmp/picoflux ]] || fail 'local platform-temp fallback did not select /tmp'
) || fail 'local macOS-compatible temporary fallback failed'

(
  export PATH="$fake_bin:$PATH"
  cat > "$fake_bin/uname" <<EOF
#!/usr/bin/env bash
printf '%s\n' Darwin
EOF
  chmod +x "$fake_bin/uname"
  resolved=$(project_automatic_base /tmp)
  physical=$(cd /tmp && pwd -P)
  [[ "$resolved" == "$physical" ]] || fail 'Darwin /tmp was not resolved to its physical platform-temp path'
)

cat > "$fake_bin/cygpath" <<EOF
#!/usr/bin/env bash
printf '%s\n' '$scratch/windows runner'
EOF
chmod +x "$fake_bin/cygpath"

echo 'project temporary-root policy tests passed'
