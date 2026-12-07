#!/usr/bin/env bash
# Full benchmark on a dedicated machine: checks, setup, dry run, full run, tarball.
# Usage: scripts/full-run.sh [--skip-quick]
set -euo pipefail
cd "$(dirname "$0")/.."

skip_quick=0
[[ "${1:-}" == "--skip-quick" ]] && skip_quick=1

die() { echo "error: $*" >&2; exit 1; }
step() { echo; echo "== $* ($(date '+%H:%M:%S'))"; }

step "Checking prerequisites"
for tool in go node pnpm envoy git make tar; do
  command -v "$tool" >/dev/null || die "$tool not found (brew install $tool)"
done
[[ -z "$(git status --porcelain)" ]] || die "working tree not clean: commit or stash first"
git pull --ff-only

if [[ "$(uname)" == "Darwin" ]]; then
  grep -q "AC Power" <<<"$(pmset -g batt)" || die "plug in the power adapter"
  if grep -Eq "lowpowermode[[:space:]]+1" <<<"$(pmset -g)"; then die "turn Low Power Mode off"; fi
  echo "Quit every other app now. Starting in 10 s (Ctrl-C to abort)."
  sleep 10
fi

step "Setup"
make setup

sysinfo=$(mktemp)
{
  echo "date: $(date -u '+%Y-%m-%dT%H:%M:%SZ')"
  echo "git: $(git rev-parse HEAD)"
  if [[ "$(uname)" == "Darwin" ]]; then
    system_profiler SPHardwareDataType | grep -vE "Serial|UUID|Provisioning"
    sw_vers
    pmset -g
  else
    uname -a; lscpu || true; free -h || true
  fi
  go version; echo "node $(node -v)"; echo "pnpm $(pnpm -v)"; envoy --version
} > "$sysinfo" 2>&1

# Keep the machine awake for the whole run.
keepawake=()
command -v caffeinate >/dev/null && keepawake=(caffeinate -dims)

if (( ! skip_quick )); then
  step "Dry run: make bench-quick (~15 min)"
  ${keepawake[@]+"${keepawake[@]}"} make bench-quick
fi

step "Full run: make bench (~3.5 h). Don't touch the machine."
marker=$(mktemp)
${keepawake[@]+"${keepawake[@]}"} make bench

run_dir=$(find results -mindepth 1 -maxdepth 1 -type d -newer "$marker" | sort | tail -1)
[[ -n "$run_dir" ]] || die "no new run directory under results/"
cp "$sysinfo" "$run_dir/system.txt"

name=$(basename "$run_dir")
tarball="$HOME/$name.tgz"
tar czf "$tarball" -C results "$name"

step "Done"
echo "run dir:  $run_dir"
echo "charts:   $run_dir/charts/index.html"
echo "tarball:  $tarball"
