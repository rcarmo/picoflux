# Picoflux performance reviews

## December 2026: automated Reeder regression gates

The P3 gates are opt-in so ordinary `make e2e` and host-variable CI do not acquire wall-clock thresholds. They are intended for the same class of quiet, CPU-limited workstation used for the measured baselines. Both targets hold the lock for the complete build/server/browser/profile run and release it before returning. The current workspace defaults to `/work/.locks/heavy.lock`; set `REEDER_HEAVY_LOCK` to use another heavy-work mutex.

```sh
# Five 300 ms samples with CPU+heap profiling enabled for every sample.
make perf-reeder-go

# Seven measured transitions after warm-up, 4x CPU, one Chromium, phone then tablet.
make perf-reeder-browser
```

`make perf-reeder-go` uses a deterministic 150-feed/3,000-entry SQLite fixture for All and Unread 150-row prefix queries, a warm 150-feed source clone, and a 180-entry Reeder route fixture rendered as 150 list rows. Every acceptance sample uses the same CPU and 4 KiB heap profiling settings; the medians therefore include fixed profiler overhead and must only be compared with baselines from this target. The byte and allocation limits catch query/rendering-shape regressions even when timing is noisy. Run artifacts and matching CPU/heap profiles remain below the project's portable temporary root under `runs/performance/`.

Version `reeder-go-v1/66e37597` records the average of two five-sample run medians and the ceilings in `performance/reeder-go-baseline-v1.json` (Intel i5-1340P, Go 1.27.4, `GOMAXPROCS=2`):

| Workload | Measured median | Failure ceiling |
|---|---:|---:|
| All prefix | 12.88 ms | 22 ms |
| Unread prefix | 10.10 ms | 17 ms |
| Warm sources | 11.79 us | 20 us |
| 150-row partial list route | 18.69 ms | 35 ms |

`make perf-reeder-browser` subscribes to the generated 240-item `perf.xml` endpoint, verifies at least 100 rendered rows, applies CDP 4x CPU throttling, and measures phone 393x852 and tablet 834x900 independently. Playwright resolves its installed browser normally; `PLAYWRIGHT_BROWSERS_PATH` overrides the install root and `REEDER_CHROMIUM_EXECUTABLE` accepts a specific executable. Each list→article and article→Back transition reports its own **two-rAF completion**, long tasks, dropped frames inferred from rAF gaps, worst frame gap, and non-recent-input CLS. The first gap starts at the transition trigger; observers are drained before disconnect, and an unsettled transition fails after 15 seconds. Seven samples run after one warm-up pair. The gate deliberately uses observed per-transition p95 ceilings rather than a universal 100 ms target: tablet pane work did not reliably fit 100 ms in three calibration runs, while tablet Back did.

Version `reeder-browser-v1/66e37597` is stored in `performance/reeder-browser-baseline-v1.json` and was calibrated at the integrated P2d fix HEAD from three seven-sample runs. Median-of-run p95 calibration and ceilings were:

| Profile/transition | Measured median p95 | Failure p95 |
|---|---:|---:|
| Phone pane | 71.0 ms | 150 ms |
| Phone Back | 65.5 ms | 110 ms |
| Tablet pane | 85.4 ms | 160 ms |
| Tablet Back | 43.2 ms | 90 ms |

Frame gaps are capped at 90 ms, dropped frames at four per transition, long tasks at two per transition, phone CLS at 0.10, and tablet CLS at 0.50. These budgets allow observed headless-host variance without hiding sustained work or layout instability. Tablet retains a measured ~0.364 CLS during pane geometry change; that is a known performance limitation, not a claim of zero CLS.

Failures identify the exact profile, transition, metric, measured value, and ceiling. Lowered-threshold proof is supported by `REEDER_GO_PERF_MULTIPLIER` and `REEDER_BROWSER_PERF_MULTIPLIER`; setting either to `0.1` makes the corresponding checker fail on the recorded result. Baseline revision changes require a fresh quiet-host calibration, an updated schema identifier and this table.

## November 2026: feed parsing, article rendering, and SQLite writes

Compared with v0.0.15, a profile-guided pass removed redundant work in four paths. The table shows medians from five runs per revision in the back-to-back confirmation round.

| Workload | Before | After | Allocation or write change |
|---|---:|---:|---|
| Mark 128 entries read/unread | 6.41 ms | 3.13 ms (−51.2%) | 696.2 → 128 SQLite row changes/op (−81.6%, including trigger writes) |
| Parse three Atom/RSS fixtures | 7.58 ms | 6.91 ms (−8.9%) | 2,949,725 → 2,575,012 B/op (−12.7%) |
| Extract article content | 6.67 ms | 6.20 ms (−7.0%) | −10.0% B/op; 62,248 → 50,822 allocs/op (−18.4%) |
| Sanitize two HTML fixtures | 5.04 ms | 5.05 ms (no clear timing change) | −5.3% B/op; 48,723 → 47,506 allocs/op (−2.5%) |
| Search 512 entries, returning 40 | 2.70 ms | 2.68 ms (no clear timing change) | 2,206 allocs/op on both revisions |

- SQLite migration v6 replaces the full-text update trigger. Marking entries read or starred, and writing unchanged titles or bodies, no longer re-indexes text. The focused CPU profile shows FTS tokenisation, deletion, and insertion under the baseline mark path and none under the candidate path. Regression tests cover the v5 upgrade, preserving existing terms, and updating the index after a title, body, or row ID change. No index rebuild is needed.
- Format detection now probes up to 4 KiB before falling back to the tolerant XML decoder. The probe eliminates the second full-feed buffer for ordinary Atom and RSS files; UTF-16, long prologs, and invalid-character cases still use the existing fallback. The full XML decode remains the largest parsing cost.
- Readability reuses a compiled code-block selector and checks ancestors only for elements it might remove. Selector compilation fell from about 21% to 1% of sampled allocation objects in the extraction profile. HTML parsing is now the main allocation cost.
- The sanitizer reuses one attribute scratch buffer per document. It still validates all attributes before emitting a tag. The HTML parse tree remains the dominant allocation source; this pass does not replace the parser or loosen filtering.

### Method and reproduction

The first round covered nine workloads: feed parsing, sanitizing, extraction, reading time, template rendering, e-ink conversion, encoding negotiation, SQLite marks, and SQLite search. A second round reran the changed workloads and the SQLite search control back-to-back; run order alternated by package. The first extraction run had noisy timings, so the table uses the second round. The unchanged controls do not establish throughput gains. These are local fixture benchmarks, not production latency measurements.

Go 1.27.4, Linux amd64, Intel i5-1340P. Each confirmation ran with two Go workers, 800 ms per benchmark sample and CPU plus 256 KiB heap sampling. The database fixture uses 512 entries, excludes setup from benchmark timing, and toggles the same 128 statuses each iteration. `sqlite-changes/op` is SQLite `total_changes()` per operation, not a byte or WAL-size measure. The focused CPU trace includes benchmark setup and both SQLite workloads; its filtered call paths isolate the mark operation. Do not compare benchmark timings with race-detector output.

Run the SQLite workloads on each revision with the same benchmark source:

```sh
GOFLAGS=-p=1 GOMAXPROCS=2 GOMEMLIMIT=900MiB MEMPROFILE_RATE=262144 \
TEST_PACKAGES=./internal/storage PROFILE_RUN_DIR="$PWD/.profiles/sqlite-bench" \
make test TEST_FLAGS='-run=^$$ -bench="^BenchmarkSQLite(PageMark|Search)$$" -benchmem -benchtime=800ms -count=5 -cpu=2'
```

Keep the CPU and heap profiles, cumulative CPU/allocated-byte/allocated-object reports, matching binaries, and logs in separate output directories for each run. See `AGENTS.md` for the profiling requirements. The workspace run receipts for this review are in `.profiles/hotspots/`.

The full `make test` run passed in 59 packages with race detection, coverage, CPU and heap profiles, and all three cumulative reports. The pure-Go Linux amd64 executable built successfully and was verified as statically linked. The largest sampled workspace working set across these runs was 2,348 MiB, excluding reclaimable file cache; no OOM occurred.

In the race suite, bcrypt fixture creation and race instrumentation remain substantial CPU costs. They do not measure feed-refresh efficiency and were left unchanged. Template parsing in the suite includes startup work; the render-only control held steady at 623 allocs/op. Remaining production candidates are full XML/HTML decoding and SQLite query/row materialisation. They need a larger mixed-traffic benchmark before altering parser or storage behavior.

## October 2026: release profiling

### E-ink conversion

900x700 RGBA e-ink conversion, same machine/workload, two-second profiled runs:

| Measure | Before | After |
|---|---:|---:|
| ns/op | 28,154,062 | 2,733,356 |
| bytes/op | 23,469,662 | 630,866 |
| allocations/op | 10 | 2 |

The old code ran CatmullRom scaling even when dimensions were unchanged.
The new path reuses the source RGBA buffer read-only and writes grayscale pixels
directly. Smaller non-RGBA and downscaled images retain the established scaler.
Reference tests compare the original luma/contrast formula, including non-zero
origins. Exact comparisons are appropriate here because the integer conversion
contract is unchanged, not because of a generated-image hash.

## Full-suite analysis

The focused race suite and full non-race suite captured CPU/heap profiles.
Storage test CPU is dominated by bcrypt fixture creation (~85% in the non-race
run): preserve security cost rather than optimizing away password hashing.
Template allocations include per-render work and parsing/setup; realistic
render benchmarks are needed before changing concurrent rendering semantics.
Sanitizer profiles include deep-nesting fixtures; short fetcher/sanitizer CPU
profiles are too sparse for speed conclusions. Allocation profiling itself is
visible overhead, so reports must not be mistaken for production throughput.

SQLite migration v5 removes entries_user_status_changed_idx, whose lookup prefix
is already covered by entries_user_status_changed_published_idx. This reduces
index maintenance/storage without removing a lookup capability. The PostgreSQL
bytea enclosure index change is deliberately not applied: SQLite already indexes
URLs directly and has no PostgreSQL btree tuple-size constraint.

## Template rendering follow-up

Immutable per-view/language templates are now cached after locale bindings are
installed, avoiding request-time cloning without sharing mutable function maps.
The cache is cleared when templates are reparsed. Profiled race tests pass.

Parallel 100-row render workload, three three-second runs, CPU capture plus
512 KiB heap sampling on both baseline and candidate:

- Baseline: 31.7–32.9 us/op, 29.4 KB/op, 728 allocations/op.
- Cached: 27.0–32.5 us/op, 17.3 KB/op, 623 allocations/op.

The clear result is ~41% fewer bytes and 105 fewer allocations per request;
latency ranges overlap, so no robust throughput speedup is claimed. Full
allocation sampling heavily distorts execution timings and was not used for
latency acceptance. Remaining profiles are dominated by html/template execution,
not clone setup. Replacing the safe template engine is not justified by this
bounded benchmark.

Full suite rerun with CPU/heap capture after changes, with analysed cumulative
CPU/alloc_space/alloc_objects tables. Short unit tests can have empty CPU samples;
the representative rendering benchmarks provide usable CPU evidence. Test
fixtures and profiler overhead remain distinct from application hotspots.

## Dependency refresh — October 6, 2026

Updated all direct Go modules and their selected transitive dependencies, retaining
modernc SQLite, plus CI actions (immutable release pins), ESLint flat configuration,
Alpine 3.24 and Go 1.27.1. The old local Go 1.26.3 had ten reachable standard-library
vulnerability findings; scanning with 1.27.1 reports none reachable. One module-only
advisory remains outside called packages/symbols; this is not a claim of no advisory
anywhere in the module graph.

Equivalent three-run CPU/heap-profiled benchmarks on the same host:
- Before refresh: render 13.11–13.62 us/op, 17.33 KB, 623 allocations;
  e-ink 2.145–2.153 ms/op, 631 KB, 2 allocations.
- Updated dependencies, old toolchain: render 12.95–13.44 us/op;
  e-ink 2.088–2.113 ms/op; allocation counts unchanged.
- Final Go 1.27.1: render 12.23–13.51 us/op; e-ink 2.170–2.227 ms/op;
  allocation counts unchanged. No material dependency-driven speedup claimed.

CPU profiles identified per-pixel offset arithmetic as a candidate. Hoisting it
passed non-zero-origin and subimage/stride reference tests but comparative timing
regressed (2.60–2.90 ms/op); discarded it, retaining the additional regression test.
Remaining allocations are chiefly HTML execution and the required grayscale output
buffer. Full profiled tests, focused race tests, vet/build and five static Linux
cross-builds passed. Alpine build verifies the binary, certificates and timezone
assets. Disposable run artifacts removed after analysis.
