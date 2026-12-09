#!/usr/bin/env bash
# Benchmarks `easyp format` against the pinned reference `buf format`.
#
# Not run in CI: timings depend on the machine. Results go to
# docs/benchmarks/format.md by hand.
#
# Datasets:
#   http.proto  google/api/http.proto from googleapis
#   testdata    EasyP's own testdata/ directory
#   googleapis  the whole googleapis checkout
#
# Each dataset runs in two scenarios: "unformatted", the files as they are,
# and "formatted", a copy of the same files rewritten by `buf format -w`, so
# that no file changes. On unformatted input buf runs the system diff once
# per changed file, which dominates its time; the formatted scenario compares
# the formatters alone.
#
# Environment:
#   BUF        path to the buf binary (default: buf in PATH); its version must
#              equal the pin in internal/format/reference/reference.json
#   GOOGLEAPIS googleapis checkout at GOOGLEAPIS_COMMIT (default: cloned into
#              ${XDG_CACHE_HOME:-~/.cache}/easyp-bench/googleapis)
#   RUNS       hyperfine runs per dataset (default 10)
#   WARMUP     hyperfine warmup runs (default 3)
#   RESULTS    directory of an earlier run: print its report without measuring
#
# Needs bash, git, go, hyperfine and jq. Prints a Markdown report to stdout;
# the raw hyperfine JSON stays in a temporary directory whose path is printed
# to stderr.
set -euo pipefail

GOOGLEAPIS_COMMIT=886464f687986b8b38392d83957a5a2ead4dcf71
RUNS=${RUNS:-10}
WARMUP=${WARMUP:-3}

die() {
  printf 'bench-format: %s\n' "$*" >&2
  exit 1
}

for tool in git go hyperfine jq; do
  command -v "$tool" >/dev/null 2>&1 || die "$tool is required"
done

REPO=$(git -C "$(dirname -- "$0")" rev-parse --show-toplevel)
PIN="$REPO/internal/format/reference/reference.json"

BUF=${BUF:-$(command -v buf || true)}
[ -n "$BUF" ] && [ -x "$BUF" ] || die "set BUF to the pinned buf binary"
want_buf=$(jq -r .buf.version "$PIN")
have_buf=$("$BUF" --version 2>&1)
[ "$have_buf" = "$want_buf" ] || die "$BUF is buf $have_buf, the reference is $want_buf"

GOOGLEAPIS=${GOOGLEAPIS:-${XDG_CACHE_HOME:-$HOME/.cache}/easyp-bench/googleapis}
if [ ! -d "$GOOGLEAPIS/.git" ]; then
  printf 'bench-format: fetching googleapis %s into %s\n' "$GOOGLEAPIS_COMMIT" "$GOOGLEAPIS" >&2
  git init -q "$GOOGLEAPIS"
  git -C "$GOOGLEAPIS" fetch -q --depth 1 https://github.com/googleapis/googleapis.git "$GOOGLEAPIS_COMMIT"
  git -C "$GOOGLEAPIS" checkout -q FETCH_HEAD
fi
[ "$(git -C "$GOOGLEAPIS" rev-parse HEAD)" = "$GOOGLEAPIS_COMMIT" ] ||
  die "$GOOGLEAPIS is not at $GOOGLEAPIS_COMMIT"

# name|working directory|path argument
DATASETS=(
  "http.proto|$GOOGLEAPIS|google/api/http.proto"
  "testdata|$REPO|testdata"
  "googleapis|$GOOGLEAPIS|."
)

SCENARIOS=(unformatted formatted)

files() {
  if [ -f "$1/$2" ]; then echo 1; else find "$1/$2" -name '*.proto' | wc -l | tr -d ' '; fi
}

# scenario_dir SCENARIO NAME DIR prints the working directory of a dataset in
# a scenario: the dataset itself, or its formatted copy under $WORK.
scenario_dir() {
  case "$1" in
    unformatted) echo "$3" ;;
    formatted) echo "$WORK/formatted/$2" ;;
  esac
}

if [ -n "${RESULTS:-}" ]; then
  # Re-render the report of an earlier run without measuring again.
  WORK=$RESULTS
  EASYP="$WORK/easyp"
else
  WORK=$(mktemp -d)
  printf 'bench-format: results in %s\n' "$WORK" >&2
  EASYP="$WORK/easyp"
  (cd "$REPO" && go build -o "$EASYP" ./cmd/easyp)

  # The formatted scenario runs on a copy of each dataset, without Git
  # metadata, rewritten by the reference buf.
  for ds in "${DATASETS[@]}"; do
    IFS='|' read -r name dir arg <<<"$ds"
    copy="$WORK/formatted/$name"
    mkdir -p "$copy"
    (cd "$dir" && tar -cf - --exclude .git "$arg") | (cd "$copy" && tar -xf -)
    (cd "$copy" && "$BUF" format -w "$arg") || die "buf format -w failed on $name"
  done

  # The benchmark is only meaningful if both tools succeed with the same
  # output, and if the formatted copies need no change.
  for scenario in "${SCENARIOS[@]}"; do
    for ds in "${DATASETS[@]}"; do
      IFS='|' read -r name dir arg <<<"$ds"
      run_dir=$(scenario_dir "$scenario" "$name" "$dir")
      out="$WORK/$name.$scenario"
      (cd "$run_dir" && "$EASYP" format "$arg" >"$out.easyp") || die "easyp format failed on $name ($scenario)"
      (cd "$run_dir" && "$BUF" format "$arg" >"$out.buf") || die "buf format failed on $name ($scenario)"
      cmp -s "$out.easyp" "$out.buf" || die "outputs differ on $name ($scenario)"
      if [ "$scenario" = formatted ]; then
        (cd "$run_dir" && "$EASYP" format --exit-code "$arg" >/dev/null) || die "$name ($scenario) is not formatted"
      fi
    done
  done

  for scenario in "${SCENARIOS[@]}"; do
    for ds in "${DATASETS[@]}"; do
      IFS='|' read -r name dir arg <<<"$ds"
      (cd "$(scenario_dir "$scenario" "$name" "$dir")" &&
        hyperfine --style basic --shell=none --warmup "$WARMUP" --runs "$RUNS" \
          --export-json "$WORK/$name.$scenario.json" \
          -n buf "$BUF format $arg" \
          -n easyp "$EASYP format $arg") >&2
    done
  done
fi

os_name() {
  case "$(uname -s)" in
    Darwin) echo "macOS $(sw_vers -productVersion) ($(uname -m))" ;;
    *) echo "$(uname -sr) ($(uname -m))" ;;
  esac
}

cpu_name() {
  case "$(uname -s)" in
    Darwin) sysctl -n machdep.cpu.brand_string ;;
    *) sed -n 's/^model name[[:space:]]*: //p' /proc/cpuinfo | head -n 1 ;;
  esac
}

# stats NAME FILE prints "median mean stddev min max" of NAME's wall-clock
# times in ms. hyperfine 2 stores per-run measurements, hyperfine 1 .times.
stats() {
  jq -r --arg name "$1" '
    .results[] | select((.name // .command) == $name)
    | (if .measurements then [.measurements[].time_wall_clock.value] else .times end)
    | map(. * 1000) | sort | length as $n
    | (add / $n) as $mean
    | [ (if $n % 2 == 1 then .[($n - 1) / 2] else (.[$n / 2 - 1] + .[$n / 2]) / 2 end),
        $mean,
        ((map((. - $mean) * (. - $mean)) | add) / ([$n - 1, 1] | max) | sqrt),
        .[0], .[-1] ]
    | map(. * 10 | round / 10) | @tsv' "$2"
}

cat <<EOF
| | |
|---|---|
| easyp | $(git -C "$REPO" describe --always --dirty) ($("$EASYP" --version 2>/dev/null | head -n 1 || true)) |
| buf | $have_buf |
| Go | $(go env GOVERSION) |
| hyperfine | $(hyperfine --version | cut -d' ' -f2) |
| googleapis | $GOOGLEAPIS_COMMIT |
| OS | $(os_name) |
| CPU | $(cpu_name) |
| Cores | $(getconf _NPROCESSORS_ONLN) |
| Runs | warmup $WARMUP, $RUNS runs |

| Dataset | Scenario | Files | buf median, ms | easyp median, ms | easyp / buf | buf mean ± σ, ms | easyp mean ± σ, ms | buf min–max, ms | easyp min–max, ms |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
EOF

for ds in "${DATASETS[@]}"; do
  IFS='|' read -r name dir arg <<<"$ds"
  for scenario in "${SCENARIOS[@]}"; do
    json="$WORK/$name.$scenario.json"
    IFS=$'\t' read -r bmed bmean bsd bmin bmax < <(stats buf "$json")
    IFS=$'\t' read -r emed emean esd emin emax < <(stats easyp "$json")
    ratio=$(jq -n "$emed / $bmed * 1000 | round / 1000")
    printf '| %s | %s | %s | %s | %s | %s | %s ± %s | %s ± %s | %s–%s | %s–%s |\n' \
      "$name" "$scenario" "$(files "$dir" "$arg")" "$bmed" "$emed" "$ratio" \
      "$bmean" "$bsd" "$emean" "$esd" "$bmin" "$bmax" "$emin" "$emax"
  done
done
