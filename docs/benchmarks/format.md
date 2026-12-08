# `easyp format` benchmarks

`easyp format` must not be slower than the reference `buf format`: its median
wall-clock time must not exceed buf's on each of three datasets
(spec [easyp-tech/easyp#259](https://github.com/easyp-tech/easyp/issues/259)):

| Dataset | Input |
|---|---|
| http.proto | `google/api/http.proto` from googleapis, one file |
| testdata | EasyP's own `testdata/` directory |
| googleapis | the whole googleapis checkout at `886464f` |

Both tools print the formatted files to stdout, which hyperfine discards. The
script first checks that both tools succeed and print identical bytes on every
dataset.

## How to run

```sh
BUF=/path/to/buf-1.75.0 scripts/bench-format.sh > report.md
```

[scripts/bench-format.sh](../../scripts/bench-format.sh) builds EasyP from the
working tree, verifies that `BUF` is the pinned version from
[reference.json](../../internal/format/reference/reference.json), fetches
googleapis at the pinned commit unless `GOOGLEAPIS` points to a checkout, and
runs hyperfine (warmup 3, 10 runs; `RUNS` and `WARMUP` override) without a
shell. It prints the environment and a Markdown table of median, mean ± σ and
min–max per tool. It needs bash, git, Go, hyperfine and jq. CI does not run
it, because timings depend on the machine.

## Results

Run on 2026-12-08. EasyP is built from `b1b718a` (the format code of this
change; the `-dirty` suffix is the uncommitted benchmark script).

| | |
|---|---|
| easyp | v1.0.1-33-gb1b718a-dirty (easyp version v1.0.2-0.20261208193503-b1b718aaf116+modified) |
| buf | 1.75.0 |
| Go | go1.27.4 |
| hyperfine | 2.0.0 |
| googleapis | 886464f687986b8b38392d83957a5a2ead4dcf71 |
| OS | macOS 27.2.1 (arm64) |
| CPU | Apple M2 Pro |
| Cores | 12 |
| Runs | warmup 3, 10 runs |

| Dataset | Files | buf median, ms | easyp median, ms | easyp / buf | buf mean ± σ, ms | easyp mean ± σ, ms | buf min–max, ms | easyp min–max, ms |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| http.proto | 1 | 31.4 | 21.5 | 0.685 | 31.9 ± 3.3 | 21.6 ± 0.3 | 28–37.7 | 21.2–22.2 |
| testdata | 33 | 357.6 | 25.7 | 0.072 | 358.2 ± 9.4 | 26.1 ± 2 | 341.5–371.3 | 24.5–31 |
| googleapis | 7450 | 84728.4 | 2054.5 | 0.024 | 85090.8 ± 4517.2 | 2066.4 ± 53.5 | 79870.5–92052.7 | 1995.7–2144.7 |

EasyP meets the contract on all three datasets.

## Why buf is slower on unformatted files

buf runs the system `diff -u` for every file whose formatting changes, one
file after another, in every mode, not only with `-d`; EasyP runs it only for
`-d`. On macOS one `diff` process costs about 10 ms, so buf's time grows with
the number of unformatted files: 3,803 of the 7,363 files under `google/`
change. The same
behaviour makes buf fail without a `diff` in `PATH` (deviation 5 in
[.spec/CLI.md](../../.spec/CLI.md#easyp-format-flags-path)).

To compare the formatters without this cost, the same googleapis files
(`google/`, 7,363 files) were first formatted with `easyp format -w`, so no
file changes and buf runs no `diff`. Same machine, hyperfine without a shell,
warmup 3, 10 runs:

| Dataset | buf mean ± σ | easyp mean ± σ |
|---|---:|---:|
| googleapis `google/`, already formatted | 2.126 s ± 0.082 s | 1.928 s ± 0.060 s |

EasyP stays about 9% faster when no file changes.
