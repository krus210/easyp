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

Run on 2026-12-09 from a clean tree at `e5b7cf3`, where EasyP formats files
in parallel, one worker per CPU.

| | |
|---|---|
| easyp | v1.0.1-73-ge5b7cf3 (easyp version v1.0.2-0.20261208210618-e5b7cf39ea1d) |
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
| http.proto | 1 | 29.2 | 22.3 | 0.764 | 29.9 ± 2 | 22.4 ± 0.6 | 27.6–33 | 21.6–23.1 |
| testdata | 33 | 367.8 | 27.2 | 0.074 | 366.6 ± 10.5 | 27.4 ± 0.8 | 350.1–381 | 26.4–28.7 |
| googleapis | 7450 | 80781.9 | 611.9 | 0.008 | 80705.5 ± 276.6 | 614.8 ± 16.3 | 80285.6–81057 | 589.4–643.7 |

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
| googleapis `google/`, already formatted | 2.100 s ± 0.075 s | 0.539 s ± 0.016 s |

EasyP is about 3.9 times faster when no file changes.
