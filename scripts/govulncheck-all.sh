#!/usr/bin/env bash
# govulncheck-all.sh — Scan every Go module in the repo for known vulnerabilities.
#
# Usage:
#   ./scripts/govulncheck-all.sh                # every module
#   ./scripts/govulncheck-all.sh api e2e        # only these module directories
#
# Modules are found through their checked-in go.mod, so a new one is scanned
# without editing this script. Test files and tagged suites are included:
# e2e, stress and chaos contain nothing else.
#
# Like plain `govulncheck`, this fails only on vulnerabilities in code we call.
# Findings we cannot fix yet are listed in govulncheck-allow.txt, per module.
#
# The standard library of the active Go toolchain is scanned too, so run this
# with a current patch release (CI sets the version).
#
# Env: GOVULNCHECK (binary, default "govulncheck"), VULN_JOBS (parallel scans).
set -euo pipefail

cd "$(dirname "$0")/.."

GOVULNCHECK="${GOVULNCHECK:-govulncheck}"
ALLOW_FILE="scripts/govulncheck-allow.txt"
TAGS="integration,e2e,upgrade,example,stress,chaos"
JOBS="${VULN_JOBS:-4}"

command -v jq >/dev/null || { echo "jq is required" >&2; exit 2; }
command -v "$GOVULNCHECK" >/dev/null || { echo "govulncheck not found: $GOVULNCHECK" >&2; exit 2; }

if [[ $# -gt 0 ]]; then
  modules=("$@")
else
  mapfile -t modules < <(git ls-files -- go.mod '*/go.mod' | xargs -n1 dirname | sort)
fi
[[ ${#modules[@]} -gt 0 ]] || { echo "no Go modules found" >&2; exit 2; }

out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

# With -format json, govulncheck exits 0 even when it finds something, so any
# other exit code means that the scan itself failed.
# Scans download modules and the vulnerability database, so a failed one is
# usually a network error. Try each scan up to three times.
scan() {
  local name=${1//\//_} attempt
  for attempt in 1 2 3; do
    if (cd "$1" && "$GOVULNCHECK" -format json -test -tags "$TAGS" ./...) \
      >"$out/$name.json" 2>"$out/$name.err"; then
      touch "$out/$name.ok"
      return
    fi
    if [[ $attempt -lt 3 ]]; then
      echo "$1: scan attempt $attempt failed, retrying" >&2
      sleep $((attempt * 5))
    fi
  done
}
export -f scan
export GOVULNCHECK TAGS out
printf '%s\0' "${modules[@]}" | xargs -0 -P "$JOBS" -I{} bash -c 'scan "$1"' _ {}

fail=0
vulnerable=0
for mod in "${modules[@]}"; do
  name=${mod//\//_}
  allowed=$(awk -v m="$mod" '!/^[[:space:]]*#/ && $1 == m {print $2}' "$ALLOW_FILE" | sort -u)

  # A finding whose first trace frame names a function is one that we call.
  if [[ ! -f "$out/$name.ok" ]] || ! found=$(jq -r '.finding // empty
      | select(.trace[0].function)
      | "\(.osv) \(.trace[0].module)@\(.trace[0].version) fixed in \(.fixed_version // "none")"' \
      "$out/$name.json" | sort -u); then
    echo "✗ $mod: scan failed"
    sed 's/^/    /' "$out/$name.err"
    fail=1
    continue
  fi

  new=$(awk 'NR == FNR {ok[$1]; next} NF && !($1 in ok)' <(printf '%s\n' "$allowed") <(printf '%s\n' "$found"))
  stale=$(comm -23 <(printf '%s\n' "$allowed") <(cut -d' ' -f1 <<<"$found" | sort -u) | grep . || true)

  if [[ -n "$new" ]]; then
    echo "✗ $mod"
    while read -r id detail; do
      echo "    $id  $detail  https://pkg.go.dev/vuln/$id"
    done <<<"$new"
    fail=1
    vulnerable=1
  elif [[ -n "$allowed" ]]; then
    echo "✓ $mod ($(wc -w <<<"$allowed") allowed)"
  else
    echo "✓ $mod"
  fi
  # Only a warning: a finding can also disappear because the database changed.
  if [[ -n "$stale" ]]; then
    echo "::warning::$ALLOW_FILE: $mod no longer needs $(tr '\n' ' ' <<<"$stale")"
  fi
done

if [[ $vulnerable -ne 0 ]]; then
  echo ""
  echo "Update the dependency. If no fix is usable yet, add the module and ID to $ALLOW_FILE with a reason."
fi
exit "$fail"
