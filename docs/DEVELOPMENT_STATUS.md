## P10-1710 — Randomized signature workspace differential

Added a deterministic 512-state differential regression that reuses one signature workspace across changing cardinalities, nil/empty maps, overlapping statistics domains, empty keys and values, nested histograms, and repeated relation indexes. Each state is checked against the fresh encoder, then reconstructed with reverse map insertion order and checked again. This is validation-only: no production behavior or cache policy changed. Focused and full Go execution remain unverified because the latest Actions run failed all five jobs before runner allocation (runner_id=0, zero steps). Details: docs/P10-1710.md.

## P10-1709 — Signature workspace shape matrix

Audited the signature encoder's scratch-buffer reuse and bounded source-index cache. Added a regression test proving that the empty-string cache sentinel is safe for the zero-value DP state, plus `BenchmarkJoinOrderSignatureWorkspaceShapeMatrix` covering empty, singleton, mixed, wide-key, and wide-distribution states with fresh-versus-reused workspace allocation reporting. Existing encoder behavior already merges sorted key domains, reuses scratch storage, clears string references, and releases oversized buffers; no speculative production change was made. Latest run `48337914747` failed before runner allocation in all five jobs (`runner_id=0`, zero executed steps); test and benchmark execution remain pending. Details: `docs/P10-1709.md`.

## P10-1708 — Cache sizing benchmark audit

Corrected the production capacity-estimator comment, clarified the bound tests, and removed per-candidate comparator closure creation from `BenchmarkJoinOrderDiscardedCacheCapacity` by using a named comparator. The benchmark continues to compare default-eight versus candidate-count preallocation across duplicate-heavy and high-cardinality streams. No production allocation policy change is made until `-benchmem` results are available. Latest run `48337319632` failed before runner allocation in all five jobs (`runner_id=0`, zero executed steps); benchmark execution remains pending. Details: `docs/P10-1708.md`.

## P10-1707 — Discarded-cache capacity benchmarks

Removed the unused frontier-capacity parameter from the sizing helper and added `BenchmarkJoinOrderDiscardedCacheCapacity`. It compares the candidate-count hint with the default-eight fallback across low-cardinality duplicate streams and high-cardinality unique streams, with signature construction excluded from the timed region. Benchmark results are pending a functioning Actions runner; no production policy change or performance claim is made. Latest run `48336785250` failed before runner allocation in all five jobs (`runner_id=0`, zero steps). Details: `docs/P10-1707.md`.

## P10-1706 — Duplicate-safe discarded-cache sizing

Corrected P10-1705's initial-capacity estimate: candidate streams may produce discarded-cache writes before the heap fills, so frontier capacity cannot be subtracted. The bound is now `min(cacheLimit, max(8, 2*candidateCount))`, accounting for at most an incoming rejected representative and a displaced heap root per candidate, with saturation before overflow. FIFO retention semantics are unchanged and allocation remains lazy. Added duplicate-first and capacity-hint tests. Tests remain unexecuted due to Actions runner allocation failures. Details: `docs/P10-1706.md`.

## P10-1705 CI status

Push runs `48335510870`, `48335568579`, and `48335585312` all failed before runner allocation across the five workflow jobs (`runner_id=0`, zero executed steps). The Go toolchain therefore did not run; formatting, unit tests, race detection, vet, fuzzing, and benchmarks remain unverified. These are runner-startup failures, not Go test failures.

## P10-1705 — Pre-size the bounded discarded-signature cache

The Join Top-K scan now estimates up to two remembered signatures per candidate (incoming rejection plus evicted heap root), including duplicate-heavy streams before heap fill, saturating at the cache limit, clamps the hint to the existing FIFO cache limit, and still allocates the map/ring lazily on the first rejection. Small scans retain the eight-entry minimum. Added boundary and lazy-allocation tests. This targets repeated map/slice growth on high-cardinality scans; no performance gain is claimed until benchmarks execute. CI runner startup remains unavailable. Details: `docs/P10-1705.md`.

## P10-1704 CI status

Push runs `48335050626` and `48335066501` both completed with all five jobs failing before runner allocation (`runner_id=0`, empty step lists). The workflow therefore did not execute Go formatting, unit tests, race detection, vet, fuzzing, or Unicode validation. This is an infrastructure-level startup failure, not a test failure reported by Go. The latest randomized FIFO differential test remains unexecuted.

## P10-1704 — Randomized discarded-signature FIFO differential

Added a deterministic 20,000-operation randomized test against an independent slice-based FIFO model. It covers duplicate hits, better/worse representative updates, eviction, reinsertion after eviction, exact retained representatives, logical ring order, and the 257-entry bound. Production behavior is unchanged. Test execution remains pending because Actions has not returned observable jobs/logs for the latest commits. Details: `docs/P10-1704.md`.

## P10-1703 — Maximum-capacity discarded-signature FIFO stress

Added a 20,000-insertion stress test at the production 4096-entry discarded-signature cache ceiling. It checks bounded map/ring sizes throughout, exact newest-window retention, duplicate representative improvement without FIFO age refresh, and correct eviction after ring wraparound. The production algorithm is unchanged. Test execution remains pending because recent Actions jobs fail before exposing steps or logs. Details: `docs/P10-1703.md`.

## P10-1702 validation update

Push runs `48333942626`, `48333953958`, and `48334023173` all failed in all five jobs with null step lists and no log URLs, including the runner smoke job. The code and boundary tests therefore remain unexecuted; this is not evidence of a Go compile/test regression. Details: `docs/P10-1702.md`.

## P10-1702 — Overflow-safe discarded-signature cache sizing

Fixed integer overflow in `joinOrderDiscardedSignatureCacheLimit`: the function now saturates at 1024 before multiplying, keeps the 64-entry minimum for capacities at or below 16, and only multiplies within the safe 17..1023 interval. Added zero, negative, minimum-int, and maximum-int regression cases. Code and tests are committed; execution validation remains pending because the latest Actions rerun still fails before exposing job steps or logs. Details: `docs/P10-1702.md`.

## P10-1701 — CI runner recovery and validation gate

Inspected the latest P10-1700 push workflow: all five jobs failed with null step lists and no log URLs, indicating no observable job execution rather than a demonstrated Go test failure. Requested a rerun; the request was accepted, but an immediate job lookup returned no records, so the rerun remains unverified. P10-1700 source tests, full suite, race detector, vet, and benchmarks remain unverified. Details: `docs/P10-1701.md`.

## P10-1700 — Nullable Record.FieldOrDefault semantics

Corrected a mismatch between the eager helper and the lazy native implementation. The M signature accepts `nullable record`; a null record now returns the optional default instead of raising a type error. The lazy path does not force the field-name expression for a null record and forces the default only when it is needed. Added source-level tests for null/present/missing/omitted-default cases, laziness, demanded default errors, and invalid non-record inputs. Implementation and tests are committed; execution validation remains pending because a functioning Go runner is unavailable. Details: `docs/P10-1700.md`.

## P10-1539 — Exact fixed-width Join skew comparison

Replaced per-comparison `math/big.Int` cross multiplication for Join skew ratios with exact 192-bit arithmetic built from `bits.Mul64` and `bits.Add64`. Three uint64 factors fit in 192 bits, so lexicographic limb comparison preserves full-width ordering without overflow or big-integer allocations. Confidence popcount is also computed once per candidate during the combined P10-1538 scan. Added a 20,000-case big.Int oracle test and comparison benchmarks. CI still fails before runner allocation; tests and measurements remain unverified. Details: docs/P10-1539.md.

## P10-1538 — Combine Join frontier reservation scans

The cardinality-reservation phase now collects confidence, smallest-cardinality, per-key NDV, and per-key low-skew candidates in one pass over the candidate source. The actual reservation calls retain their previous order and stable sorting, preserving protected-slot and eviction semantics. Added generated-versus-ranked differential coverage and a 512-candidate benchmark. CI runner allocation still fails before any steps execute; tests and benchmark results remain unverified. Details: docs/P10-1538.md.

## P10-1537 — Cache generated Join frontier signatures across selection passes

The multi-pass generated Top-K frontier now lazily caches each candidate signature on first access. This avoids repeatedly scanning and sorting identical statistics maps during heap selection and baseline/confidence/cardinality/NDV/skew reservations. The cache is allocated only for generated inputs exceeding the frontier limit; ranked and all-fit paths retain their prior behavior. Added cache stability coverage and a four-pass rebuild-versus-reuse benchmark; existing generated/ranked differential and sorted-reference tests remain applicable. CI runner allocation remains unavailable before execution, so no tests or benchmark gains are claimed. Details: docs/P10-1537.md.

## P10-1536 — Merge Join DP signature key sorting

State-signature generation now gathers distinct-statistic keys and non-zero max-frequency-only keys into one reusable workspace and sorts their disjoint union once. It emits the original two independently ordered signature sections by filtering the shared order, preserving exact encoding and zero-orphan semantics. Added an exact interleaved-key fixture, repeated-workspace determinism checks, and allocation benchmarks for 0/4/16/64 orphan keys. CI runner allocation remains unavailable before execution; no tests or benchmark gains are claimed. Details: docs/P10-1536.md.

## P10-1535 — Join DP subset-map allocation and lookup reuse

The transition path now keeps each destination subset map in a local variable, reusing it for signature lookup, Pareto pruning, frontier ranking, and diagnostics rather than repeatedly indexing the outer subset map. Newly created maps reserve eight entries to reduce early growth while avoiding a full 32-entry reservation for every subset. Retained replacement maps are explicitly published back to the outer state table. Existing exhaustive-oracle (96 generated seeds, 3–7 relations), permutation, Pareto, and end-to-end allocation benchmarks cover behavior. CI runner allocation remains broken before execution; no test or performance result is claimed. Details: docs/P10-1535.md.

## P10-1534 — Reuse candidate masks across Pareto states

Moved Join DP candidate-mask computation from each retained state to the relation-subset bucket. Since adjacency union depends only on the subset, all Pareto states now reuse the same scalar candidate mask. Updated scan-equivalence fuzz and sparse/dense tests, and added eight-state recompute-vs-reuse benchmark cases. CI runner allocation remains broken before steps execute (runner_id=0); tests and benchmark results are pending. Details: docs/P10-1534.md.

## P10-1533 — Bitmask-based Join DP candidate enumeration

Replaced the per-state full relation scan with a neighbor-mask union over the current prefix, then enumerated only unjoined adjacent relations via set bits. Predicate collection and estimation paths are unchanged. Added scan-equivalence fuzz/property coverage, sparse/dense boundary tests, a scan-vs-mask benchmark, and a dedicated CI fuzz campaign. Actions runner allocation remains broken before execution (`runner_id=0`); validation and benchmark results are pending. Details: docs/P10-1533.md.

## P10-1532 — Fuzz equivalence for Join-order Pareto summaries

Added a bounded fuzz target comparing summary-assisted DP-state dominance with the exact measured predicate in both directions. Generated states vary sparse/empty statistic maps, nested histograms, zero-valued entries, and feedback/accuracy lineage. Added a dedicated one-minute CI fuzz campaign. Actions still fails before runner allocation (`runner_id=0`, zero executed steps), so compilation and all test/benchmark results remain unverified. Details: docs/P10-1532.md.

## P10-1531 — Fuzz coverage for single-frequency histogram merge

Added a bounded fuzz target that compares compact-count single-frequency merges with the expanded-event reference implementation, seeded with empty, repeated, and mixed-frequency inputs. Added a dedicated one-minute GitHub Actions fuzz campaign. Runner allocation is still failing before any steps execute (`runner_id=0`), so compilation and all test/benchmark results remain unverified. Details: docs/P10-1531.md.

## P10-1530 — Histogram merge boundary coverage and benchmarks

Added explicit descending-order boundary tests for the single-frequency path (prepend, middle insert, append, equal bucket, full replacement, empty source, and full removal), plus a benchmark comparing the specialized path with expanded-event reference merging at 256/4,096/65,536 buckets. The benchmark reports allocations and throughput but makes no performance claim until executed. Tests/race/vet/benchmarks remain pending a functioning Go runner. Details: docs/P10-1530.md.

## P10-1529 — Single-frequency histogram delta merge

Histogram deltas with at most one distinct removed and one distinct added frequency now use a dedicated one-pass merge path. It validates multiplicities and output-length bounds, and avoids temporary compact frequency slices plus the general sorting setup. Added 2,000 randomized differential cases against the expanded-event reference and invalid-input/immutability coverage. CI tests remain pending because hosted runner allocation is failing before steps begin; no measured speedup is claimed. Details: docs/P10-1529.md.

## P10-1499 — Skip sorting singleton histogram frequency sets

Compact histogram merging now bypasses sorting for zero- and one-entry removed/added frequency sets, while retaining the general sort for larger sets. Added a single-frequency merge regression that also verifies input histogram/maps are not mutated. Extended benchmark cardinalities to 1/8/128. No measured performance claim is made; CI runner startup remains unavailable, so tests/race/vet/benchmarks are pending. Details: docs/P10-1499.md.

## P10-1498 — Batch publication failure isolation

Corrected the randomized compact-merge differential generator to produce only valid removal multiplicities bounded by the source histogram. Added Catalog atomicity tests proving a malformed second delta cannot publish or mutate the original snapshot/revision/source version, and a stale expected revision cannot replace a newer snapshot. Actions still fails before runner allocation (runner_id=0, steps=0); Go tests/race/vet/benchmarks remain unexecuted. Details: docs/P10-1498.md.

## P10-1497 — Direct merge from compact histogram multiplicities

Batch histogram finalization now merges compact (frequency, multiplicity) entries directly: it sorts distinct removal/addition entries, streams the immutable source histogram while consuming removals, and builds one final output slice. It no longer expands event-sized removed/added slices or creates a full-size retained-histogram copy. Added 4,000 deterministic randomized comparisons against the expanded reference, invalid-removal regressions, and allocation benchmarks (128/2,048/16,384 events; 8/128 distinct frequencies). Actions runner startup still fails before test execution; tests/race/vet/benchmarks remain pending, with no measured performance claim. Details: docs/P10-1497.md.

## P10-1496 — Exact-capacity histogram event materialization

Batch finalization now counts compact event multiplicities with an explicit maximum-slice-length guard, allocates each expanded removed/added frequency slice at exact capacity, and fills it once. Finalization returns contextual errors and the Catalog batch API propagates them before publication. Added exact capacity/multiset/empty/oversized-count tests and allocation-reporting benchmarks against geometric append growth (128/2,048/16,384 events; 8/128 distinct frequencies). CI runner startup still fails; tests/race/vet/benchmarks remain pending and no measured performance claim is made. Details: docs/P10-1496.md.

## P10-1495 — Compress pending batch histogram events

The ordered batch workspace now tracks pending removed/added histogram events as per-vector frequency multiplicity maps. Opposing events cancel online; only unmatched frequencies remain, bounding retained event metadata by distinct pending frequencies rather than total delta events. Finalization expands the net counts and performs one histogram merge per affected vector. Counter overflow is rejected. Added 3,000 deterministic randomized differential cases, overflow coverage, and allocation-reporting benchmarks for 128/2,048/16,384 events at 8/128 distinct frequencies. Hosted Actions still fail before runner startup; local tests/race/vet/benchmarks remain pending and no speedup is claimed. Details: docs/P10-1495.md.

## P10-1494 — Defer ordered-batch histogram maintenance

The ordered Catalog batch path now accumulates per-vector removed/added frequency events while applying exact bucket updates in order, then normalizes the net event multisets and merges each affected original histogram once immediately before publication. Matching intermediate frequency events are canceled first, preventing an intermediate value introduced and removed inside the batch from leaking into the final histogram. Max frequency is refreshed from the finalized histogram; source snapshot storage remains immutable. Added targeted cancellation and sequential-equivalence tests; the existing 32 × 96 deterministic batch differential suite remains in place. CI/test/race/vet/benchmarks remain pending because hosted runners fail before startup (runner_id=0, steps=[]). Details: docs/P10-1494.md.

## P10-1493 — Reuse batch-owned frequency histograms

Ordered delta batches now detach each changed vector's histogram once and then compact/merge subsequent histogram updates in-place. Capacity is reused where possible and grown amortized with slices.Grow. Public detached updates and single-delta catalog updates retain the allocation-returning path. Added 3,000 deterministic differential cases plus multi-delta backing-array reuse and source-snapshot isolation coverage. Tests/race/vet/benchmarks remain pending due to hosted runner startup failures (runner_id=0, steps=[]); no measured performance claim is made. Details: docs/P10-1493.md.

## P10-1492 — High-cardinality batch workspace benchmark

Added a validated 10,000-distinct-value fixture covering both single-column and composite-key distributions. New allocation-reporting benchmarks compare sequential detached delta application with reusable COW batch workspace application for batch sizes 1, 8, and 32; every iteration checks the final row count. No speedup is claimed before execution. Benchmark/tests/race/vet remain pending because Actions jobs still fail before runner startup (runner_id=0, steps=[]). Details: docs/P10-1492.md.

## P10-1491 — Multi-seed differential validation for ordered delta batches

Expanded ordered Join-statistics batch differential coverage from one seed to 32 reproducible seeds, each with 96 generated delta positions. Added no-op deltas interleaved with mutations to exercise batch workspace lifecycle boundaries. Every batch is compared with sequential detached application, fully validated, and checked against its generated row count. Tests remain unexecuted because Actions retries still fail before runner startup (runner_id=0, steps=[]); no pass is claimed. Details: docs/P10-1491.md.

## P10-1490 — Disjoint-range fast paths for histogram additions

mergeJoinFrequencyHistogram now handles additions with no removals as two contiguous copies when the sorted addition range lies wholly before or after the existing descending histogram. Equal boundary frequencies are preserved. The fast path returns detached storage and leaves immutable source histograms untouched; overlapping ranges and removals retain the general merge. Added prepend/append/equal-boundary ownership regressions and allocation-reporting benchmarks at 256/4,096/65,536 buckets with 1/8/64/512 additions. Tests, race tests, and benchmarks remain unexecuted because Actions jobs still fail before runner startup (runner_id=0, steps=[]); no performance gain is claimed. Details: docs/P10-1490.md.

## P10-1479 — Histogram reuse and zero-net delta invariant

Corrected the trusted COW fast path so an unchanged vector is reusable only when both RowsAdded and RowsRemoved are zero. Equal net row count is insufficient: a zero-net mutation still requires every complete key vector to account for both additions and removals. Added a regression test. The incremental histogram merge now returns the existing histogram storage when sorted removed and added frequency multisets are identical, avoiding retained/merged slice allocation for token replacements that preserve the frequency distribution. Added storage-reuse coverage. Tests/race tests/benchmarks remain unexecuted; no measured performance claim is made. Details: docs/P10-1479.md.

## P10-1478 — Allocation reduction in Join delta application

Removed the per-vector changed-token union map by collecting old/new frequencies in two passes over added/removed token maps. Histogram removal now sorts the small removed-frequency slice and uses a two-pointer scan instead of allocating a frequency-count map. Delta processing accumulates per-vector removed/added row totals while applying bucket updates and verifies they exactly match relation-level RowsRemoved/RowsAdded, eliminating a full scan of every distinct bucket for sparse updates. Public API validation and detached-result semantics remain unchanged; the fast path is private to immutable Catalog snapshots. Added a regression test for inconsistent per-vector row deltas. Tests/benchmarks remain unexecuted; no measured performance claim is made. Details: docs/P10-1478.md.

## P10-1477 — Trusted-snapshot validation fast path for Join deltas

Removed redundant whole-snapshot validation from the private Catalog delta pipeline. Catalog snapshots are fully validated at initial publication and remain immutable; the private delta path now checks delta-domain completeness, arithmetic, changed-bucket totals, and derived statistics, while requiring unchanged vectors to retain the same relation row count. Private owned publication skips the duplicate full validation, whereas public Publish/PublishIfRevision and ApplyTableJoinStatisticsDelta retain full validation. This allows P10-1476's incremental histogram merge to avoid a second full histogram sort in the trusted path. Added regression coverage for result validity and row-count changes without vector deltas. Tests/benchmarks remain unexecuted; no performance claim is made. Details: docs/P10-1477.md.

## P10-1476 — Incremental Join-frequency histogram maintenance

Delta updates now maintain descending frequency histograms by removing the old frequencies of changed tokens, sorting only their replacement frequencies, and linearly merging them with the retained histogram. Duplicate frequency multiplicities are preserved, and unchanged histogram data is not modified. Removed the temporary known-vector membership map: exact delta-map cardinality plus per-vector presence checks reject missing and unknown vectors. Added 500 deterministic full-sort differential cases, duplicate-frequency/isolation coverage, and incremental-vs-full-sort benchmarks at 10,000 distinct values with 1/8/64/512 changed tokens. Tests and benchmarks remain unexecuted; no performance claim is made. Details: docs/P10-1476.md.

## P10-1475 — Copy-on-write for exact Join-statistics deltas

Introduced private `applyTableJoinStatisticsDelta(..., shareUnchanged)` for immutable catalog snapshots. Public `ApplyTableJoinStatisticsDelta` retains full detached-copy semantics. Catalog delta workflows now copy aggregate outer maps, share unchanged nested distributions/histograms/key-vector metadata, and clone only changed key-vector buckets before mutation. Empty add/remove distributions reuse unchanged buckets and histograms without rebuilding/sorting them. Added mixed-delta isolation and no-op tests plus full-clone-vs-COW allocation benchmarks at 16/256/2,048 vectors. Tests/benchmarks have not been executed; no performance claim is made. Details: docs/P10-1475.md.

## P10-1474 — Owned publication for exact Join-statistics deltas

Removed redundant full-snapshot copies from the delta workflows. A private `snapshotByRevision` captures an immutable shallow snapshot view; public `GetByRevision` still deep-clones before returning. A private `publishIfRevision` accepts ownership only for fresh `ApplyTableJoinStatisticsDelta` results, while public `PublishIfRevision` always retains defensive cloning. Both `ApplyDeltaAndPublish` and `CollectDeltaAndPublish` now use this internal path, preserving revision CAS and snapshot immutability. Added detached-read regression coverage and an allocation benchmark. Tests/race/benchmarks have not been run; no speedup is claimed. Details: docs/P10-1474.md.

## P10-1473 — Relation-only cloning for Join statistics catalog

`GetRelation` no longer deep-clones the complete snapshot and discards `CompleteKeyVectors`; it captures the immutable relation under the shared lock, unlocks, and clones only the relation maps/slices returned to the optimizer. Added `cloneJoinOrderRelation` and reused it in full snapshot cloning to centralize nested-map isolation and remove duplicate copy code. Added mutation-isolation/source-version coverage and an allocation benchmark with 512 complete key vectors. Tests and benchmarks have not yet been executed; no performance result is claimed. Details: docs/P10-1473.md.

## P10-1472 — Concurrent read paths for Join statistics catalog

Changed the catalog's synchronization primitive to `sync.RWMutex`. `Get`, `GetByRevision`, `Usage`, and `SortedNames` now take shared read locks; publication, invalidation, removal, and compare-and-publish retain exclusive locks. Snapshot cloning remains outside the lock because catalog-owned snapshots are immutable after publication. Added concurrent reader/writer stress coverage and a parallel-read allocation benchmark. Also corrected a mismatched read unlock in `GetByRevision` discovered during the lock conversion, and removed a duplicate `fmt` import in the existing catalog test file. Go tests and benchmarks remain unexecuted; hosted Actions jobs have continued to fail before running steps. Details: docs/P10-1472.md.

## P10-1471 — Min-heap FIFO eviction for Join statistics catalog

The capacity-pressure path now builds a local FIFO min-heap instead of sorting every eligible snapshot. Heap construction is O(n), and removing k oldest entries costs O(k log n), while the no-eviction path still returns before candidate allocation. Replacement exclusion and deterministic publication-order/name ordering are preserved. Added deterministic equivalence coverage against a sorted FIFO reference, including tied order values, plus allocation-reporting benchmarks at 256, 4,096, and 16,384 entries across eviction fractions. Tests and benchmarks remain unexecuted because GitHub Actions jobs fail before recording any steps. Details: docs/P10-1471.md.

## P10-1470 — Zero-allocation no-eviction fast path and planner benchmarks

The Join statistics catalog eviction planner now checks both capacity budgets before building its candidate slice. Publications with sufficient entry-count and byte headroom return immediately without planner allocations or sorting; constrained publications retain deterministic FIFO eviction. Added an allocation regression assertion and benchmarks for no eviction, one eviction, moderate multi-eviction, and 4,096-entry pressure. Tests and benchmarks are committed but not yet executed; hosted Actions runner startup failures remain unresolved. Details: docs/P10-1470.md.

## P10-1469 — Linear-time Join statistics catalog eviction planning

Both catalog publication paths now share a non-mutating FIFO eviction planner. It sorts eligible snapshots once and selects the oldest entries until entry-count and retained-byte budgets fit, avoiding repeated map scans as the eviction list grows. Replacement entries are excluded, and catalog mutation still occurs only after planning succeeds. Added deterministic tests for replacement exclusion, byte-budget FIFO order, impossible capacity, and planner non-mutation. Go tests were not executed in this session; validation remains pending. Details: docs/P10-1469.md.

## P10-1458 — Reuse histogram bucket key hashes

Histogram fingerprinting now reuses the bucket key hash when mixing the associated frequency, eliminating a second string-hash pass per bucket while preserving the existing fingerprint values. Added a reference-equivalence regression test, expanded fused grouping/summary equivalence coverage to 512 and 1024 candidates, and added a legacy-vs-optimized microbenchmark. Test execution remains pending due hosted runner startup failures. Details: docs/P10-1458.md.

## P10-1457 — Reuse compatibility key fingerprints

Flat compatibility grouping now passes its already-computed NDV and MaxFrequency key-set fingerprints into candidate summary construction, eliminating the duplicate map walks. Summary-only key fingerprint counters and a regression test verify the grouping path performs no second pass and retains identical summary fingerprints. Tests and benchmarks remain pending due hosted runner startup failures. Details: docs/P10-1457.md.

## P10-1456 — Statistic key-set fingerprint prefilters

Candidate summaries now cache order-independent key-set fingerprints for NDV and MaxFrequency maps. A mismatch rejects incompatible statistic domains before repeated exact map walks; a match still requires the original exact per-key checks. Regression coverage includes different domains, synthetic collisions, and valid same-domain dominance. CI execution remains pending; no runtime speedup is claimed. Details: docs/P10-1456.md.

## P10-1455 — Early histogram fingerprint rejection

Summarized dominance now compares histogram content fingerprints before traversing exact statistics maps. A mismatch rejects immediately; a match still requires exact nested-map equality, so fingerprints are only a negative filter and never proof of equality. Added regression coverage for mismatch, simulated collision, and exact equality. Test and benchmark execution remains pending due hosted runner startup failures. Details: docs/P10-1455.md.

## P10-1454 — Cache candidate states in flat Pareto entries

Flat compatibility-group entries now retain each candidate's `joinOrderDPState` value beside its key and immutable summary. The in-place frontier loop uses those cached values for exact dominance comparisons instead of repeatedly looking up states by key in the map. Struct copies retain nested map references rather than cloning statistic maps; the original map remains authoritative and deletion still uses stable keys. This removes repeated map lookups from the comparison hot loop without changing pruning semantics. Test execution and benchmarks remain pending because hosted Actions fail before runner startup. Details: docs/P10-1454.md.

## P10-1453 — In-place Pareto frontier compaction

The production flat Pareto pruner now compacts retained candidates directly into the consumed prefix of each sorted compatibility-group range. It no longer allocates a separate frontier slice. Dominated candidates and newly dominated frontier members are deleted from the state map as decisions are made. Exact dominance checks and stable ordering remain unchanged. Updated the multi-group regression test to assert zero frontier-buffer allocations. Differential/property tests and benchmarks remain unexecuted because hosted Actions jobs fail before runner startup; no timing improvement is claimed. Details: docs/P10-1453.md.

## P10-1452 — Reuse Pareto compatibility-group frontier storage

The flat partitioned Pareto pruner now determines the maximum compatibility-group width and allocates one summarized frontier buffer for the complete pruning pass. Each group reuses that buffer. Added a regression test with 20 candidates and four groups of increasing widths, asserting one allocation and unchanged one-survivor-per-group behavior. Tests and benchmarks remain unexecuted because hosted Actions runner startup has been failing; no speedup is claimed. Details: docs/P10-1452.md.

## P10-1451 — Single-growth CSR candidate collection

CSR candidate collection now counts the selected bucket lengths before appending, ensures destination capacity once, and then appends the same bucket ranges in the same order. Added a regression test requiring zero allocations when the scratch buffer is preallocated for the exact result size. Focused/full execution and benchmarks remain pending because hosted Actions jobs fail before runner startup. No measured speedup is claimed. Details: docs/P10-1451.md.

## P10-1450 — Mutually exclusive Join predicate indexes

Removed duplicate index construction from dense Join graphs. Predicate validation now counts relation degrees in a fixed-size stack array. After density dispatch, dense graphs build only the CSR pair index; sparse graphs build only adjacency lists. Connectivity validation reuses the selected representation. Added AdjacencyIndexBuilds diagnostics and a regression assertion that exactly one index family is constructed. Added a fair build-plus-collection benchmark comparing adjacency, CSR, and hybrid dispatch across relation counts, pair coverage, and parallel predicate counts. Test and benchmark execution remains pending because GitHub-hosted jobs continue to fail before runner startup; no speedup is claimed. Details: docs/P10-1450.md.

## P10-1450 — Mutually exclusive Join predicate indexes

Removed duplicate index construction from dense Join graphs. Predicate validation now counts relation degrees in a fixed-size stack array. After density dispatch, dense graphs build only the CSR pair index; sparse graphs build only adjacency lists. Connectivity validation reuses the selected representation rather than requiring adjacency lists on every path. Added AdjacencyIndexBuilds diagnostics and strengthened the collection diagnostics test to assert exactly one index family is constructed. Focused/full execution and benchmarks remain pending on a functioning Go runner; no performance gain is claimed without measurements. Details: docs/P10-1450.md.

## P10-1449 — Dense CSR topology plan stability

Added end-to-end stability coverage for dense chain, star, and branched Join graphs. Each fixture explicitly verifies CSR dispatch and records CSR collection transitions with no adjacency fallback transitions. Predicate rotations and endpoint/key reversals must preserve the selected relation order, estimated work, per-step row estimates, and per-step Join-key NDV estimates. The test and plan entry are committed; Go execution is still pending because the hosted runner has previously failed before startup. No test pass or performance gain is claimed until a functioning runner executes the focused/full suite and benchmarks. Details: docs/P10-1449.md.

## P10-1345 — Join statistics freshness and generation conflicts

Added explicit statistics/current data-generation metadata and freshness states (unknown/current/stale/conflict). Cost estimation discards NDV and hot-bucket evidence when the recorded generation differs from the current generation, while preserving independent row and candidate observations. Operator-stat aggregation now detects mixed data generations and marks the result conflicted instead of silently combining counters. Added freshness classification, stale-statistics fallback, and mixed-generation merge regressions. Version values are caller-supplied; the runtime does not invent a table mutation counter. Local Go tests/race/vet were not run. Details: docs/P10-1345.md.

## P10-1344 — Preserve zero-valued Join distribution observations

Added independent observation flags for Join NDV, duplicate-row count, and maximum bucket size. The streaming hash-build path marks all three only after the build index has been fully constructed and published, so measured zero (including all-fallback builds) is no longer conflated with absent telemetry. Stats aggregation preserves the flags, and the cost estimator classifies quality from per-counter presence rather than nonzero values. Legacy callers remain compatible: nonzero counters continue to imply observation. Added regressions for zero-valued complete distributions and stats merging. Local Go tests/race/vet were not run. Details: docs/P10-1344.md.

## P10-1186 — Skip heap setup when the complete frontier fits

Ranked frontier retention now directly deduplicates into the result map when candidate count is at most the requested limit, avoiding heap and positions-map setup when no eviction is possible. Duplicate representatives still use the existing comparator; baseline reservation remains satisfied because all unique candidates fit. Added all-fit parity coverage and 8/16/32/64-candidate allocation benchmarks. Tests and benchmarks have not been executed in this environment. Details: `docs/P10-1186.md`.

## P10-1185 — Reuse signature sorting scratch and broaden Join graph benchmarks

Canonical signature encoding now reuses one value-key sorting scratch slice across multi-value distributions, allocating it only when a bucket actually needs sorting; singleton distribution paths remain allocation-free. Added 8/10/12-relation star and sparse connected-graph benchmarks with allocation reporting, alongside the existing chain cases. Tests and benchmarks have not been executed in this environment. Details: `docs/P10-1185.md`.

## P10-1184 — Reduce signature allocations and scale Join planning benchmarks

`joinOrderStateSignature` now bypasses temporary sorting slices for singleton distinct-key maps, singleton exact-frequency maps, and singleton value buckets; multi-entry canonical ordering is unchanged. Added nil/empty and singleton signature regression coverage, plus deterministic 8/10/12-relation chain planning benchmarks with allocation reporting. Tests and benchmarks have not been executed in this environment. Details: `docs/P10-1184.md`.

## P10-1183 — Reuse canonical signatures during Join DP frontier pruning

The optimizer now collects each subset map's existing canonical signature alongside its state and passes pre-ranked entries directly to heap-based frontier retention, avoiding a second signature encoding pass. Feedback budget selection also uses the matched-candidate count gathered during collection. The signature-generating wrapper remains for existing tests. Added parity tests for ranked retention and count-based budgets. No benchmark or test pass is claimed pending execution. Details: `docs/P10-1183.md`.

## P10-1182 — Reuse Join DP frontier candidate storage

Join DP now reuses one optimizer-local scratch slice when collecting subset states for frontier pruning, avoiding a fresh candidate-slice allocation at each pruning event. The bounded frontier policy, signature semantics, ranking, baseline reservation, and retained-map ownership are unchanged. P10-1181's 12-relation regression and allocation benchmark exercise this path. No measured speedup or test pass is claimed pending execution. Details: `docs/P10-1182.md`.

## P10-1181 — Twelve-relation Join DP pressure coverage

Added a maximum-size (12 relation) connected-chain optimizer regression test and an allocation-reporting planning benchmark. The test checks full, unique relation ordering and intermediate row/NDV estimate counts. Production planning semantics are unchanged pending benchmark execution. Hosted Actions remains blocked before runner startup; no test or benchmark pass is claimed. Details: docs/P10-1181.md.

## P10-1180 — Join frontier signature and duplicate-state regression coverage

Fixed a remaining float64-to-uint64 work-field fixture in the frontier equivalence test. Added nil/empty-map signature normalization and feedback-bit distinction coverage, plus duplicate-heavy allocation benchmarks at 128/512/2048 candidates. Production retention semantics are unchanged. Hosted Actions remains blocked before runner startup; no test or benchmark pass is claimed. Details: docs/P10-1180.md.

## P10-1179 — Heap versus sorted-reference frontier benchmarks\n\nAdded a test-only sorted-and-deduplicated reference implementation and an allocation-reporting benchmark using the same candidate sets and K=128 as the production heap benchmark. Sizes 128/512/2048 are covered. This enables an apples-to-apples comparison without retaining the old algorithm in production. No performance claim is made before execution. CI still fails before runner assignment; details: docs/P10-1179.md.\n\n## P10-1178 — Join optimizer compile-time fixes\n\nAdded the missing strconv import required by canonical state-signature encoding and corrected a frontier benchmark assignment from float64 to uint64. These were source-level compile defects exposed by reviewing code while GitHub Actions jobs were failing before runner startup. Runtime validation remains pending a functioning Actions runner. Details: docs/P10-1178.md.\n\n## P10-1177 — Randomized differential verification for Join DP Frontier\n\nAdded a deterministic 300-case randomized test that compares bounded heap retention with a sorted-and-deduplicated reference across limits 1–8 and baseline reservation modes. The generated cases include duplicate signatures and different work/order rankings. CI remains blocked before runner steps; no local test result is claimed. Details: docs/P10-1177.md.\n\n## P10-1176 — Deduplicate Join DP candidates before Top-K retention\n\nThe bounded max-heap now tracks retained canonical signatures and keeps only one best-ranked representative per unique state. This restores the prior sorted-scan behavior when duplicate states appear before the frontier limit, preventing duplicates from consuming K slots and hiding later unique states. Added sorted-reference regression coverage across multiple limits and baseline-reservation modes. Go validation remains pending an Actions runner that reaches its steps. Details: docs/P10-1176.md.\n\n## P10-1175 — Top-K heap for Join DP frontier retention

Replaced full candidate sorting with a bounded max-heap, reducing ranking work from O(N log N) to O(N log K) while retaining the same deterministic ordering and baseline-lineage reservation. Added sorted-reference equivalence tests and allocation-reporting benchmarks at 128/512/2048 candidates. Benchmark results await a functioning CI runner. Details: docs/P10-1175.md.

## P10-1174 — Cache signatures while ranking Join DP frontier

Frontier retention now computes each candidate's canonical signature once and reuses it through sorting and map construction, avoiding repeated nested-map encoding inside the comparator. Ordering and baseline reservation are unchanged. Added deterministic retention coverage. Recent Actions jobs failed before recording any steps, so Go tests remain unverified. Details: docs/P10-1174.md.

## P10-1173 — Reuse Join DP signature scratch storage

The signature encoder now reuses one value-key scratch slice across exact distributions instead of allocating one per key. Canonical sorting and encoded output remain unchanged. Added map-insertion-order determinism coverage. Validation pending. Details: docs/P10-1173.md.

## P10-1172 — Share Join DP metric history

Replaced three per-transition metric-slice copies with an immutable parent-linked history. Winning-plan materialization restores the public arrays in forward order; relation-order handling is unchanged. Added branch/materialization tests and a benchmark. Validation pending. Details: docs/P10-1172.md.

## P10-1171 — Share immutable singleton Join DP statistics

Singleton starting states now share the common initial distinct-count and max-frequency maps. DP transitions retain copy-before-write semantics, so each branch still owns mutable updates. This removes redundant initial map copies per relation. Validation pending. Details: docs/P10-1171.md.

## P10-1170 — Reduce exact Join frequency-map copying

Removed temporary nested-map wrapper clones and now clone an exact propagated frequency distribution once before sharing it between equivalent key identities. Initial input distributions remain independently copied. Added clone-isolation coverage and an allocation benchmark. Validation pending. Details: docs/P10-1170.md.

## P10-1169 — Reduce Join DP state-signature formatting overhead

Replaced repeated fmt formatting with deterministic length-prefixed byte encoding using strconv.AppendUint. Added delimiter-heavy deterministic-signature regression and allocation-reporting benchmark. This targets formatting overhead only; no speedup is claimed before benchmark execution. Validation pending. Details: docs/P10-1169.md.

## P10-1168 — Allocate Join DP frontier budget by actual subset coverage

Frontier pruning now derives a per-subset budget from candidate states that actually consumed matching positive-weight feedback. Subsets with no matched state retain the legacy 128-state budget; partial coverage scales the confidence budget toward its configured floor or ceiling. Baseline reservation and deterministic ordering remain intact. Added coverage regressions. Validation pending. Details: docs/P10-1168.md.

## P10-1167 — Exclude zero-weight observations from Join DP confidence aggregation

Frontier confidence now averages only positive-weight stage observations. Zero-weight records no longer dilute active evidence; a supplied all-zero set retains the 32-state exploration floor, while no feedback retains the 128-state legacy budget. Added mixed-weight and all-zero regressions. Exact-HEAD validation remains pending. Details: docs/P10-1167.md.

## P10-1166 — Zero-weight Join feedback is not an applied observation

A matching stage fingerprint with zero WeightPercent no longer marks a DP state as feedback-applied or heuristic. Its cardinality estimate and plan lineage therefore remain identical to the no-feedback path. The documented P10-1165 low-confidence frontier-budget policy is unchanged. Added a regression comparing order, row estimates, work, and heuristic classification. Details: docs/P10-1166.md.

Validation is pending; no gofmt, focused/full Go test, race, or vet pass is claimed. The latest inspected hosted Actions jobs failed before recording any execution steps, so they provide no source-level test result.

## P10-1157 — Fail-closed snapshot load path validation

Hardened `LoadWithReport` to reject unsafe snapshot filesystem objects and OS path/I/O errors instead of silently falling back to the peer slot. Missing slots and content corruption with a valid peer retain their existing recovery semantics. Added tests for symlink primary/previous slots when the peer contains a valid snapshot. Existing concurrent in-process and independent-process Save/Load generation tests cover serialization; no duplicate concurrency test was added. Details: `docs/P10-1157.md`.

Validation is pending; no local Go test/race/vet pass is claimed.

## P10-1156 — Fail-closed snapshot save slot validation

Hardened Save so only genuinely missing slots are treated as empty. Unsafe filesystem paths and OS path/I/O errors now fail closed. A content-corrupt slot is tolerated only if the opposite slot is valid; when both slots are unusable, Save refuses to overwrite either evidence file. Existing corrupt-primary/valid-previous recovery remains supported. Added regression tests for unsafe primary directory plus valid backup and two corrupt slots, including byte-for-byte evidence preservation. Details: `docs/P10-1156.md`.

Validation remains pending; no local Go test, race, vet, or fuzz pass is claimed.

## P10-1155 — Persistent tracker shutdown and recovery retries

Added lifecycle regression coverage for failed final flush, lock-release failure, retry, idempotent Close, and startup load failure. Tests assert pending observations survive failed flushes, the lifecycle lock is not released before persistence succeeds, a release retry does not repeat a successful Save, and startup failures release acquired locks. The implementation's existing retry semantics are now explicitly guarded. Details: `docs/P10-1155.md`.

Validation remains pending; no local Go test, race, vet, or fuzz pass is claimed.

## P10-1154 — Snapshot path identity and filesystem boundaries

Hardened snapshot loading against symlink and non-regular path slots. The reader now Lstats before opening, validates the opened handle is regular, and compares file identity with `os.SameFile` to detect path replacement between checks. Added tests for symlink rejection without modifying its target and explicit directory rejection. Details: `docs/P10-1154.md`.

Validation remains pending; no local Go test, race, or CI pass is claimed.

## P10-1153 — Dual-generation snapshot consistency boundaries

Added regression tests for Save rejecting divergent snapshots that claim the same generation, with byte-for-byte assertions that neither primary nor previous file is modified. Added LoadWithReport coverage proving a newer valid previous generation is selected with accurate source, generation, and recovery reason. Details: `docs/P10-1153.md`.

Validation remains pending; no local Go test, race, or CI pass is claimed.

## P10-1152 — Atomic snapshot temporary-file cleanup error propagation

Fixed a silent error-loss path in the atomic snapshot writer: pre-commit temporary-file cleanup errors are now joined with the original failure, and Close errors during failure unwinding are retained. Cleanup is skipped after successful rename commit. Added regression coverage proving the previous destination remains intact and an unremovable orphan is reported for inspection. Details: `docs/P10-1152.md`.

Validation remains pending; no local Go test or race pass is claimed.

## P10-1151 — Concurrent stale-lock recovery contention tests

Added repeated concurrent contention tests for token-verified and uninitialized lifecycle-lock recovery. Twelve contenders race per iteration; the tests require exactly one winner, no leftover quarantine path, and successful fresh lock reacquisition. The tests explicitly do not claim to fence a new writer that starts after operator confirmation; callers must quiesce all writers. Details: `docs/P10-1151.md`.

Validation remains pending; these tests have not been executed locally. CI currently fails before recording job steps, so no pass is claimed.

## P10-1150 — Read-only persistence health inspection

Added `InspectJoinOrderAccuracyPersistence`, combining both lock states with primary/previous snapshot metadata and validation results. Corrupt and non-regular files are reported without modifying evidence. The API is explicitly best-effort and does not infer writer liveness or authorize recovery; stable operational assessment requires writers to be quiesced. Added tests for missing files, valid/corrupt slots, active lifecycle locks, and non-regular paths. Details: `docs/P10-1150.md`.

Validation remains pending. The repository's latest Actions runs fail before job steps are recorded; no test, race, vet, or fuzz pass is claimed.

## P10-1149 — Read-only snapshot lock inspection

Added `InspectJoinOrderAccuracyLocks`, which reports lifecycle and snapshot-I/O lock states without changing the filesystem. The report distinguishes missing and empty directories and exposes owner tokens only from regular files, enabling an auditable operator recovery sequence. Added tests for missing locks, empty locks, initialized locks, invalid paths, and symlink safety. Details: `docs/P10-1149.md`.

Validation remains pending. The latest Actions run had all five jobs fail before recording any steps; no Go test or race pass is claimed.

## P10-1148 — Recovery of locks interrupted before owner initialization

Added additive recovery APIs for lifecycle and snapshot-I/O lock directories left empty when a process exits between directory creation and owner-token persistence. Recovery requires explicit no-active-writer confirmation, quarantines the directory under a unique name, and verifies that it remains empty before deletion. If evidence appears during the transition, the directory is restored and recovery fails closed. Added tests for confirmation, non-empty evidence preservation, lifecycle reacquisition, and I/O lock recovery. Details: `docs/P10-1148.md`.

Validation remains pending: this environment has not run Go tests, and the latest exact-HEAD Actions run failed before recording job steps. No test pass is claimed.

# P10-1147 — Cross-process snapshot I/O serialization

Added a separate `<snapshot>.io.lock` for each snapshot transaction. FileStore Save and LoadWithReport now acquire it before the instance mutex, while PersistentTracker retains its separate lifecycle lock. Cleanup uses lifecycle → I/O → instance-mutex ordering. Added independent subprocess writers, a concurrent subprocess reader, generation-loss assertions, lock-release checks, timeout/retry coverage, and explicit owner-token-guarded stale I/O lock recovery. Public Store interface and snapshot schema remain unchanged. Exact-HEAD tests have not yet been executed; no gofmt/test/race/vet pass is claimed. Details: docs/P10-1147.md.

# P10-1147 — Cross-process snapshot I/O serialization

Added a separate `<snapshot>.io.lock` for each snapshot transaction. FileStore Save and LoadWithReport now acquire it before the instance mutex, while PersistentTracker retains its separate lifecycle lock. Cleanup uses lifecycle → I/O → instance-mutex ordering. Added independent subprocess writers, a concurrent subprocess reader, generation-loss assertions, lock-release checks, and timeout/retry coverage. Public Store interface and snapshot schema remain unchanged. Exact-HEAD tests have not yet been executed; no gofmt/test/race/vet pass is claimed. Details: docs/P10-1147.md.

# P10-1146 — Post-rename crash recovery and scoped temp cleanup

Added subprocess termination coverage after backup Rename and primary Rename, verifying exact persisted generations and deterministic recovery. Added age-bounded orphan-temp cleanup guarded by the lifecycle lock and explicit confirmation that no unmanaged writer is active. Temporary names now include a target-path hash; cleanup only touches the current store's scoped regular files and ignores old unscoped names. Added concurrent Save/Load, lock-contention, age-validation, and missing-directory tests. Exact-HEAD test execution remains pending; no Go test/race/vet/gofmt pass is claimed. Details: docs/P10-1146.md.

Extended the atomic write failure matrix to include Chmod failure in addition to create/write/file-Sync/Close/Rename.

Added a subprocess crash-boundary regression: the child exits immediately after temp-file Sync and before Rename; the parent verifies the prior primary remains loadable and the orphan temp is not treated as committed state. Exact-HEAD test execution remains pending.

# P10-1145 — Atomic snapshot write fault injection

Added per-store private file-operation injection and deterministic failure tests for CreateTemp, Write, file Sync, Close, and Rename. Pre-rename failures must preserve destination bytes and remove temporary files. Added Save-level primary rename failure recovery coverage. Directory Sync remains explicitly best-effort after Rename. Subprocess crash tests and exact-HEAD validation remain pending; no Go test/race/vet/gofmt pass is claimed. Details: docs/P10-1145.md.

Follow-up hardening: backup rotation now preserves the highest valid generation regardless of slot; schema probing classifies future versions before strict field decoding, including future-only fields. Added matching regression tests. Exact-HEAD execution remains pending.

# P10-1144 — Join accuracy snapshot integrity and recovery provenance

Promoted Join accuracy snapshots to V3 with SHA-256 integrity verification. V1/V2 are migrated in memory; migrated snapshots are sealed when rotated into backup. Added LoadWithReport with selected path, schema, generation, integrity status, and recovery reason. Equal-generation divergent copies are rejected. Added tamper, provenance, conflict, and rename-failure preservation tests. Deterministic injection for every OS write/sync boundary and exact-HEAD validation remain pending; no test/race/vet/gofmt success is claimed. Details: docs/P10-1144.md.

# P10-1143 — Join accuracy snapshot migration and monotonic generations

Promoted the on-disk schema to V2 with a generation counter and explicit V1-to-V2 migration. File saves allocate the next generation above both primary and previous snapshots; recovery selects the highest valid generation and refuses overflow before changing files. Added migration, generation-order, and overflow tests. Future-schema fail-closed behavior remains in place. Validation is pending; no Go test/race/vet/gofmt success is claimed. Details: `docs/P10-1143.md`.

# P10-1142 — Join accuracy snapshot schema compatibility boundary

Centralized the current schema version and added `ErrUnsupportedJoinOrderAccuracySnapshotVersion`. Loading now refuses to fall back from a future-schema primary; saving refuses to overwrite a future-schema primary or backup. Added tests for typed rejection and byte-for-byte preservation. No speculative legacy migration was added because no documented prior schema fixture exists; see `docs/P10-1142.md`. Validation is pending; no Go test/race/vet/gofmt success is claimed.

# P10-1141 — Previous-generation Join accuracy snapshot recovery

Added a `.previous` generation to `FileJoinOrderAccuracyStore`. A previous generation is refreshed only from a fully decoded and validated primary snapshot; corrupt/missing primary content cannot overwrite the known-good backup. `Load` validates the primary and falls back to `.previous`, retaining the not-found sentinel only when both files are absent. Added tests for corrupt-primary fallback, missing-primary fallback, and backup preservation. Details: `docs/P10-1141.md`. Validation remains pending; no test/race/vet/gofmt success is claimed.

# P10-1140 — Explicit operator-confirmed stale Join accuracy lock recovery

Added `RecoverStaleJoinOrderAccuracyLock`, an explicit recovery API that requires both the exact persisted owner token and caller confirmation that no active writer remains. It atomically quarantines the lock directory, rechecks ownership, then removes it; no PID/age-based automatic stealing is used. If post-rename verification fails, restoration is attempted. Added tests for missing confirmation, mismatched token, and successful recovery followed by reacquisition. Details: `docs/P10-1140.md`. Validation remains pending because Actions jobs fail before runner steps/logs; no Go test/race/vet/gofmt success is claimed.

# P10-1139 — Subprocess contention and crash semantics for Join accuracy locks

Added test-binary subprocess coverage for real cross-process lock ownership: a child holds the lock while the parent times out, and parent acquisition succeeds after child release. A second scenario exits the child without releasing; the owner marker remains, new acquisition fails closed, and explicit cleanup after confirming child termination permits reacquisition. Lock ownership now includes a random token checked on release so an old release closure cannot remove a replacement owner's directory. Automatic stale-lock stealing remains intentionally disabled; recovery requires operator confirmation. Details: `docs/P10-1139.md`. Tests have not executed: current Actions jobs fail before steps/runner allocation, so no validation pass is claimed.

## P10-1138 — Cross-process Join accuracy lifecycle serialization

Added optional `JoinOrderAccuracyLifecycleLocker` support. The file store now acquires an atomic directory lock before restoring a persistent tracker and retains it for the complete managed lifecycle, preventing another managed writer from loading stale state while the first is active. Waits are bounded (30 seconds by default, configurable with `LockTimeout`). Startup failures release ownership; successful Close releases it only after the final flush. Added independent-store contention, release, startup-cleanup, and idempotence tests. This is cooperative shared-filesystem locking; direct Load/Save calls bypass it, and a process crash leaves a lock directory requiring operator recovery. Details: `docs/P10-1138.md`. Tests and formatting remain unverified because hosted Actions has not executed workflow steps.

## P10-1137 — Managed persistent Join accuracy lifecycle

Added `PersistentJoinOrderAccuracyTracker` to coordinate execution observations, adaptive optimization, periodic snapshots, explicit Flush, and final Close. Startup restores validated history and creates a new tracker only for the typed not-found sentinel; corrupt files and other storage errors fail closed. Failed saves retain accepted in-memory observations and dirty state for retry, with an explicit durability-pending error. The file store now distinguishes a missing snapshot from malformed data or I/O failure. Tests cover autosave intervals, restart/deduplication, retry, close, corrupt state, and concurrent observations. Single-process only; cross-process writers require transactional coordination. Details: `docs/P10-1137.md`. Full repository validation remains unverified.## P10-1136 — Durable Join accuracy snapshots

Added versioned deep export/restore for Join accuracy tracker state, including retained stage samples, stage eviction order, execution-ID deduplication, and capacity settings. Added a storage interface and a standard-library JSON file implementation with bounded reads, strict decoding, restrictive permissions, and same-directory temporary-file replacement. Convenience helpers save and reload trackers through any store implementation. The file adapter is single-process; separate processes or instances writing the same path require external serialization. Added ObserveStats to consume the existing TableExecutionStatsSnapshot contract directly. It requires the snapshot plan fingerprint to match the expected plan ID, verifies relation order, uses explicit Join node IDs in execution order, delegates clean-completion and attribution checks to the existing stats adapter, and requires the caller to supply the observation timestamp because the snapshot only contains elapsed duration. Details: docs/P10-1136.md. Full repository validation remains unverified while Actions fails before runner allocation.


## P10-1135 — Bounded automatic Join stage accuracy tracking

Added a concurrency-safe, standard-library-only `JoinOrderAccuracyTracker` with caller-bounded rolling samples and execution-ID deduplication. It aligns observed and estimated cardinalities stage by stage, derives full statistics-aware prefix fingerprints, calculates overflow-safe relative-error percentages, and returns detached accuracy summaries. Zero actual rows with non-zero estimates are represented as maximum error. Added `OptimizeInnerJoinOrderWithAccuracyTracker` to feed the tracker's snapshot into the existing freshness-, confidence-, and baseline-protected optimizer. Statistics drift creates a separate stage history. The tracker is process-local; durable persistence and cross-process coordination remain future work. Details: docs/P10-1135.md. The new tracker files were formatted with gofmt and passed an isolated race-enabled harness with stand-in surrounding API types; this is not a repository integration test. Full repository validation remains unverified because hosted runners have not executed workflow steps.


## P10-1134 — Accuracy-gated adaptive Join feedback and baseline protection

Added an adaptive Join optimizer entry point that requires per-stage historical accuracy evidence, scales feedback weight by mean absolute relative estimation error, and fails closed when evidence is absent or undersampled. Existing statistics-bound stage fingerprints provide the drift boundary: refreshed row counts, key distributions, histograms, or residual evidence no longer match prior feedback. The adaptive entry point compares the feedback candidate with the no-feedback baseline and falls back when estimated work exceeds the configured regression tolerance, exposing FeedbackRejectedReason. Accuracy summaries remain caller-maintained; the guard compares estimated work, not measured elapsed time or resource consumption. Details: docs/P10-1134.md.

No Go validation pass is claimed until a runner executes workflow steps on exact HEAD.


## P10-1133 — Statistics-bound stage identity and feedback freshness

Expanded stage fingerprints to cover relation cardinalities and all join statistics, canonicalized histogram order, and included residual value-frequency maps in predicate identity. Added caller-supplied execution timestamps, complete-coverage timestamp bounds in calibration, and a conservative oldest-sample timestamp on adapted stage evidence. Added an explicit freshness-aware optimizer API with injected clock/max-age policy, linear weight decay, stale/unknown evidence fallback, and future-time rejection. Details: docs/P10-1133.md.

No Go validation pass is claimed until CI runs actual steps; previous hosted runner failures occurred before step execution.


## P10-1132 — Stage-scoped execution feedback in Join DP

Added stage fingerprints based on ordered relation prefixes and predicate identity, a calibration-to-stage-feedback adapter, and `OptimizeInnerJoinOrderWithExecutionFeedback`. DP candidate expansion now applies observations only on exact matching prefixes, before downstream cardinality propagation, work calculation, and frontier retention. Unmatched feedback is ignored; applied feedback marks the resulting plan heuristic. The existing optimizer API remains unchanged. Feedback validation rejects empty/duplicate fingerprints, invalid sample counts, and weights above 100%. Details: `docs/P10-1132.md`.

Time decay remains deferred until feedback carries trustworthy observation timestamps. Hosted Actions runner startup is still failing before steps execute; no Go validation pass is claimed.


## P10-1131 — Plan-scoped calibrated cardinality blending

Added `BlendJoinExecutionCalibration`. It requires an exact caller-supplied expected plan fingerprint match, reuses P10-1130 sample/stability assessment, and returns detached stage-aligned cardinality priors. Observed-data weight is capped by policy and scales with independent sample count up to a configured cap. Weighted blending uses `math/big` to remain safe at uint64 boundaries. Rejected evidence returns no adjusted estimate. The API does not mutate JoinOrderPlan or base statistics; direct DP candidate-frontier integration remains a separate follow-up because the optimizer needs an explicit stage-to-candidate mapping. Details: `docs/P10-1131.md`.

Hosted Actions still fails before workflow steps start. No Go test/race/vet/fuzz/benchmark success is claimed.


## P10-1130 — Join execution calibration acceptance policy

Added `AssessJoinExecutionCalibration` and `JoinExecutionCalibrationPolicy`. The policy requires a configurable minimum number of distinct executions and bounds per-stage relative dispersion. The assessment validates unique execution IDs, sample counts, stage shape, and min/median/max ordering; computes ceil((max-min)/max(median,1)) percentages with overflow-safe big-integer arithmetic; and returns explicit advisory rejection reasons for insufficient or unstable samples. The result is detached and does not mutate optimizer estimates or table statistics. The caller must bind PlanID to the exact plan fingerprint. Tests cover acceptance, insufficient samples, unstable stages, malformed evidence, and uint64 boundaries. Details: `docs/P10-1130.md`.

Validation remains unverified because hosted runners have been failing before workflow steps execute. No Go test/race/vet/fuzz/benchmark success is claimed.


## P10-1129 — Multi-execution Join cardinality calibration

Added `JoinExecutionCalibration` and `CalibrateJoinExecutionFeedback`. Independent executions are aggregated only when they share one plan fingerprint, have unique non-empty execution IDs, and provide the same non-zero number of stage observations. The detached result carries deterministic execution IDs plus per-stage min/median/max cardinalities. Even-sample median arithmetic avoids uint64 overflow. The calibration is read-only and does not overwrite base table statistics or automatically retrain the optimizer. Added coverage for aggregation, identity/order, overflow, malformed samples, and input alias isolation. Details: `docs/P10-1129.md`.

Validation is not yet verified: hosted Actions jobs have been failing before any workflow steps start; no Go test/race/vet/fuzz/benchmark success is claimed.


## P10-1128 — Strict Join execution report to optimizer feedback adapter

Added `JoinExecutionFeedbackFromReport` to convert builder-validated, detached Join execution reports into optimizer feedback without losing plan or execution identity. The adapter preserves stage order and copies observed cardinalities; it rejects malformed stage counts/ordinals, relation-order mismatches, duplicate or inconsistent Join node IDs, missing or inconsistent output observations, and invalid/duplicate predicate mappings. Added valid multi-stage conversion, source-alias isolation, and malformed-report matrix tests.

Validation remains unverified: the latest GitHub Actions jobs fail before any workflow steps execute (empty step arrays). No passing Go test, race, vet, fuzz, formatting, or benchmark result is claimed. Details: `docs/P10-1128.md`.


## P10-1116 补充 — Histogram 顺序兼容

统计可信度分类对 Histogram 采用多重集合比较，先排序副本再与精确频率桶比较，符合 `JoinOrderRelation` 对输入顺序不作要求的约定；增加了乱序但内容一致的回归用例。Commits: `f3b932a`, `b8b0653`, `1c588f6`.

## P10-1116 — Join 优化器统计证据诊断

`JoinOrderPlan` now exposes per-predicate `StatisticsEvidence`: both sides' exact/estimated/unavailable confidence, key-vector names, exact-join eligibility, and reasons. Base-input exact frequency matching now requires the confidence classifier to confirm complete, internally consistent frequency evidence; conflicting aggregate metadata cannot be consumed by the exact path. Residual selectivity is not mislabeled as an exact join. Added optimizer regression tests for exact evidence, contradictory NDV, missing statistics, and residual predicates. Details: `docs/P10-1116.md`.

Commits: `686f11d` (diagnostic model), `be1c837` (exact-path guard), `3fa9e0a` (tests), `58aa7a2` (docs).

## P10-1115 — 统计发布边界修复与可信度分类（补充）

`PublishIfRevision` now validates before conditional publication, closing the CAS bypass. Added `ClassifyJoinOrderKeyStatistics` returning exact / estimated / unavailable confidence with reason and covered-row count. Exact evidence requires complete positive per-value frequencies and consistency with any available NDV, max-frequency, and histogram metadata; contradictory aggregates downgrade confidence. Tests cover empty/partial/invalid distributions, aggregate-only metadata, contradictory metadata, and absent statistics. Details: `docs/P10-1115.md`.

Commits: `f2f8f21`, `a1136d2`, `81ed5a6`, `3fd3191`, `0575346`, `bd25476`.

CI: runs `48080913164` and `48080900869` failed before job execution (`runner_id=0`, zero steps). Tests remain unverified.

## P10-1115 — 统计发布边界修复与可信度分类

Fixed a publication bypass: `PublishIfRevision` now validates exact-statistics invariants before estimating, copying, locking, or evicting. Added `ClassifyJoinOrderKeyStatistics` with exact / estimated / unavailable confidence, covered-row counts, and human-readable reasons. Exact classification requires positive value-frequency buckets to cover every row; NDV/max-frequency/histogram-only and partial evidence remain estimated. Added coverage tests for empty relations, partial/invalid maps, aggregate-only metadata, unavailable metadata, and invalid key vectors. Details: `docs/P10-1115.md`.

Commits: `f2f8f21` (CAS validation), `a1136d2` (confidence classification), `81ed5a6` (tests).

Validation: hosted Actions has not executed job steps due to runner allocation failure; tests are not claimed as passing.

## P10-1114 — Join 统计快照不变量与读取隔离

Added `ValidateTableJoinStatistics` and enforced it at both catalog publication entry points. Exact distributions must cover the declared row count; bucket counts, NDV, maximum frequency, and descending histograms must agree; empty/duplicate vectors and stray map entries are rejected. Added malformed-snapshot rejection and detached-read tests for `GetByRevision` and `GetRelation`. Existing concurrency/eviction tests remain the broader catalog lifecycle coverage. Details: `docs/P10-1114.md`.

Implementation commits: `0af9247`, `b996476`; tests: `a5609b1`.

Validation: awaiting hosted runner; no passing test result claimed.

## P10-1113 — Null Key、并发 CAS 与统计基准

Added exact null-scalar frequency scan/delta regressions (null remains hashable under the runtime join key contract), a 24-goroutine same-revision CAS test requiring exactly one winner, and allocation-reporting full-recompute versus incremental-delta benchmarks. Benchmarks are authored but not yet executed; no performance claim is made. Details: `docs/P10-1113.md`.

Implementation/test commits: `e5d10b6`, `9d3c47b`, `52fb85f`, `bbc6bcf`.

Validation: hosted Actions runner allocation still fails before job steps; tests and benchmarks have not been executed by CI.

## P10-1112 — Join 统计增量差分测试基础

Added deterministic generated differential coverage for 64 successive add/remove mutation rounds. Each incremental catalog publication is compared with a fresh full Table scan across row counts, single/composite key NDV, maximum bucket frequency, sorted histograms, exact value-frequency maps, and complete key-vector metadata. Fixed random seed makes failures reproducible; duplicate-heavy values and empty deltas are included. Details: `docs/P10-1112.md`.

Implementation/test commit: `1e16261`; fixture cleanup: `241573a`.

Validation: no test execution is claimed; hosted runner allocation has repeatedly failed before job steps start.

## P10-1111 — 增量发布安全回退与完整重算

Added `ApplyTableMutationChainOrRecomputeAndPublish`: try strict endpoint-validated incremental publication first; on validation/application error, rescan the final Table using the current snapshot's relation name and complete key vectors, then publish via the same expected-revision CAS. A revision miss does not trigger a scan or retry; scan failure leaves the old snapshot intact and reports both causes. Added fallback parity and stale-revision tests. Details: `docs/P10-1111.md`.

Implementation commits: `2794b43`, `d98e8f6`; tests: `b843cb7`.

Validation: latest hosted Actions failures occurred before runner allocation (`runner_id=0`, zero steps); no passing Go test result is claimed.

## P10-1110 — ChangeSet 与 Table 快照一致性校验

Added `ValidateTableChangeSetAgainstTables` to verify endpoint versions, compatible schemas, removed-row availability, and final row multiset equality (including duplicate multiplicity) using runtime structural equality. Added `ApplyTableMutationChainAndPublishValidated`, which validates the composed delta against retained base/final snapshots before incremental publication. The non-validated endpoint variant remains for callers without the base snapshot and cannot prove row-content correspondence. Tests cover valid/invalid contents, duplicate rows, missing removals, version/schema mismatch, and composed chains. Details: `docs/P10-1110.md`.

Implementation commits: `0186b62`, `a3fd772`; tests: `4beaa94` and endpoint-chain coverage.

Validation: pending hosted CI; no passing Go test result claimed.

## P10-1109 — Contiguous Table mutation ChangeSet composition

Added `ComposeTableChangeSets` for validated, contiguous version chains. It aggregates row deltas using multiset semantics (intermediate additions/removals remain as a cancelling pair), normalizes operation type, rejects gaps/invalid members, and owns output slices. Added `ApplyTableMutationChainAndPublish` and unified single/chain publication through one validation and revision-guarded path. Tests cover composition, cancellation pairs, gaps, nil/empty input, and ownership. Details: `docs/P10-1109.md`.

Implementation commits: `49d2bbf`, `e788db8`; tests: `f7ec4ea`.

Validation: awaiting exact-HEAD Actions. No passing Go test result is claimed until the runner executes.

## P10-1108 — Table ChangeSet structural validation

Added `TableChangeSet.Validate()` and integrated it into `ApplyTableMutationAndPublish`. It checks monotonic non-zero version transitions, supported mutation operation names, record-typed delta rows, and operation direction consistency while preserving valid zero-row/no-op mutations. Added table-driven validation tests. This is structural validation only; source-row equality remains outside its contract and source-version/revision checks remain in the publisher. Details: `docs/P10-1108.md`.

Implementation commits: `08634e1`, `33afbdd`, `47adac3`; tests: `d8a5752`, `2d93e61`.

Validation: awaiting exact-HEAD CI. Previous Actions failures had zero executed steps; no passing test result is claimed.

## P10-1107 — Immutable Table ChangeSet ownership regressions

Added test coverage proving ChangeSet reads return detached row slices, caller mutation cannot alter the retained record, and Table clones preserve snapshot version identity while owning independent ChangeSet storage, and 64 concurrent first readers observe one published version identity. Test-only; no runtime/API/dependency/StandardLibraryVersion change. Details: `docs/P10-1107.md`.

Validation: covered by commits `9d5754f` and `a5e8f9e`, documented by `e6af21a` and `6f9eca6`. Exact-HEAD hosted CI has not yet produced a Go test result; recent Actions runs have failed before runner steps start. No passing test result is claimed.

## P10-1106 — Table versions and mutation ChangeSets

Added process-local immutable Table snapshot versions and detached row-level ChangeSets for eager InsertRows, ReplaceRows, and RemoveRows. Clones and materialized representations preserve snapshot identity and attached ChangeSets. Added ApplyTableMutationAndPublish to validate source-version lineage, collect exact row deltas, and publish through catalog revision CAS. Tests cover change metadata, materialization preservation, and incremental/full-rescan parity. Lazy RemoveRows remains deferred and does not claim an exact delta. See `docs/P10-1106.md`.

Implementation and regression tests are committed. Hosted Actions runner allocation has prevented execution; no passing Go test result is claimed.

## P10-1105 — Incremental exact Join statistics

Added exact observed-row delta collection and application for single and composite Join key vectors. The delta updater validates row and bucket arithmetic, rejects incomplete distributions, and recomputes NDV, frequency histograms, and maximum bucket sizes. The statistics catalog now supports revision-CAS publication, revision reads, atomic delta-and-publish, and source-version regression protection. See `docs/P10-1105.md`.

Implementation and regression tests are committed. Hosted Actions runner allocation has prevented test execution; no passing test result is claimed.

## P10-1104 — Versioned Join statistics catalog

Added a concurrency-safe bounded catalog for detached Join statistics snapshots. Snapshots carry caller-owned source versions and monotonic catalog revisions; stale versions are cache misses. The catalog supports source-version and revision-guarded invalidation, optimizer-ready relation retrieval, entry and estimated-byte budgets, and deterministic FIFO eviction. Added a collect-and-publish helper that leaves existing snapshots intact when collection fails. The byte budget is a payload estimate, not an exact heap measurement. Details: `docs/P10-1104.md`.

Implementation and regression tests are committed. Hosted Actions runner allocation failures have prevented job execution; no passing test result is claimed.

## P10-1103 — Runtime collection of exact Join statistics

Added `CollectTableJoinStatistics` to scan materialized or repeatable lazy tables and derive row counts, NDV, exact per-value frequencies, maximum bucket frequency, and deterministic descending histograms for requested single or composite key vectors. It reuses the physical Join key encoder and refuses partial distributions when any row contains an unsupported value. The returned `JoinOrderRelation` feeds directly into `OptimizeInnerJoinOrder`. Details: `docs/P10-1103.md`.

Implementation and regression tests are committed. Hosted Actions runner allocation failures have prevented job execution; no passing test result is claimed.

## P10-1102 — Composite-key and exact residual Join distributions

Extended Join-order metadata to support exact composite-key histograms and caller-supplied exact post-residual frequency distributions. Valid filtered distributions now produce exact row counts, NDV, skew, and can propagate into subsequent single-key-vector joins. Invalid/inapplicable metadata safely falls back to heuristic estimates and explicitly downgrades the DP state. Exact histogram multiplication and accumulation now reject uint64 overflow rather than reporting saturated values as exact. Details: `docs/P10-1102.md`.

Implementation and regression tests are committed. Hosted Actions runner allocation failures have prevented job execution; no passing test result is claimed.

## P10-1101 — Multi-stage exact Join key-distribution propagation

Extended DP states to retain complete exact value-frequency distributions for join-key vectors. Exact distributions now flow through eligible single-key, no-residual Join stages, allowing later joins to calculate exact overlap, output cardinality, NDV, and maximum bucket frequency. DP signatures include the distributions to avoid merging statistically different paths. Incomplete, multi-predicate, and residual-filter cases conservatively fall back to heuristic estimates. Details: `docs/P10-1101.md`.

Implementation and regression tests are committed. Hosted Actions runner allocation failures have prevented job execution; no passing test result is claimed.

## P10-1100 — Exact value-frequency overlap for base-table joins

Added optional complete value-to-frequency maps and exact first-stage base-table equi-join cardinality based on shared key values. Incomplete maps safely fall back to NDV estimation; disjoint complete maps correctly estimate zero matches. Later stages remain heuristic until intermediate value distributions can be propagated. Details: `docs/P10-1100.md`.

Implementation and regression tests are committed. Hosted Actions runner allocation failures have prevented test execution; no passing test result is claimed.

## P10-1099 — Histogram-backed Join skew statistics

Added optional per-key-vector frequency bucket summaries to Join-order relation metadata. The optimizer now derives skew bounds from the largest histogram bucket when no explicit positive maximum is supplied, with explicit maximum metadata taking precedence. Observations are bounded by source and intermediate row counts. Added regression coverage. Details: `docs/P10-1099.md`.

Implementation and tests are committed. Hosted Actions has recently failed before job steps start (runner ID zero); no passing test result is claimed.

## P10-1098 — Bound propagated Join frequency by intermediate cardinality

Fixed Join-order skew propagation so carried and newly introduced maximum-frequency estimates never exceed the current intermediate row estimate. The product-based key-alignment proxy is now bounded before it enters DP state, preventing impossible bucket counts from compounding across joins. Added zero-selectivity coverage and updated multi-stage skew expectations. Details: `docs/P10-1098.md`.

Implementation and tests are committed. Hosted Actions currently fails before executing any job steps (runner allocation unavailable); no Go test result is claimed.

## P10-1097 — Bound and validate Join-order frequency priors

Added regression coverage for maximum-key-frequency clamping, zero/unknown-frequency fallback to the deterministic square-root prior, heuristic labeling, and immutability of caller-owned metadata. Removed a duplicate P10-1096 index entry from README. Details: `docs/P10-1097.md`.

Implementation and tests are committed. The latest inspected Actions run failed before runner allocation (all five jobs had empty step lists); no Go test result is claimed. Local test execution is unavailable in this environment.

## P10-1086 — Path-sensitive DP state frontier

Extended subset-DP join ordering to retain multiple states per relation subset, keyed by intermediate row count and deterministic propagated-NDV signatures. Identical statistical states are deduplicated; different path-dependent states remain eligible for later expansions. A bounded frontier retains at most 128 states per subset and marks retained states heuristic when truncation occurs. Added state-signature determinism and sensitivity tests. Details: `docs/P10-1086.md`.

Implementation and regression tests are committed. CI validation remains pending; no successful Go test result is claimed.

## P10-1085 — Subset-DP Join ordering

Replaced factorial order enumeration with subset dynamic programming, supporting connected cyclic predicate graphs, multiple equality predicates between relation pairs, and up to 12 relations. The optimizer applies every predicate crossing the current joined subset, carries intermediate row/NDV estimates, and uses deterministic lexicographic tie-breaking for equal-work plans. Added cycle, multi-predicate, and 12-relation tests. The one-best-state-per-subset model remains a heuristic when statistics are path-dependent. Details: `docs/P10-1085.md`.

Implementation and regression tests are committed. CI validation is pending; no successful Go test result is claimed.

## P10-1084 — Residual predicate selectivity

Added optional rational residual selectivity to Join-order predicates. The planner applies the exact integer ratio after equality-key cardinality estimation, uses the filtered estimate for cost and subsequent NDV propagation, and marks plans using this estimate as heuristic. Invalid ratios are rejected. Added regression tests for fractional and zero selectivity malformed inputs, and overflow-safe integer scaling. Details: `docs/P10-1084.md`.

Implementation and regression tests are committed. Validation is pending; no successful Go test result is claimed.

## P10-1083 — Composite equality-key support

Extended Join-order predicates with matching left/right key-column lists while preserving the single-column API. Composite NDV estimates are supplied per side under a deterministic local key-group name, and the optimizer uses them for cardinality estimation and intermediate NDV propagation. Added coverage for side-specific key names, composite cardinality, mismatched arity, and empty key components. Joint NDV is not inferred from individual columns. Details: `docs/P10-1083.md`.

Implementation and regression tests are committed. Validation is pending; no successful Go test result is claimed.

## P10-1082 — Intermediate Join-key NDV propagation

Extended the left-deep Join-order search to carry per-relation/key distinct-value estimates across intermediate results. Each join caps retained NDVs by the output row estimate and propagates the equality-key NDV as the intersection upper bound from both inputs. The selected plan exposes per-step equality-key NDVs alongside intermediate row counts. Correlation, histograms, ranges, null fractions, and multi-predicate selectivity remain out of scope. Details: `docs/P10-1082.md`.

Implementation and regression coverage are committed. Validation is pending; no successful Go test result is claimed.

## P10-1081 — Bounded inner-join order optimization

Added a cost-based left-deep inner-join ordering API for connected predicate trees of 2–8 relations. It enumerates legal orders, estimates intermediate cardinalities and cumulative work, uses saturating arithmetic, and applies deterministic equal-cost tie-breaking. It explicitly rejects disconnected/cyclic/malformed graphs and does not reorder outer/semi/anti joins. Details: `docs/P10-1081.md`.

Implementation and regression tests are committed. Validation is pending; no successful Go test result is claimed.

## P10-1080 — Join output cardinality estimation

Added `EstimateJoinCardinality` and its input/result types. The estimator supports all eight Join kinds, uses deterministic integer arithmetic with saturating multiplication, derives a square-root distinct-key prior when statistics are missing, clamps inconsistent distinct-key estimates to input row counts, and treats empty-side cardinality as exact. Documented the uniformity/independence assumptions and added tests for all Join kinds, empty inputs, missing/inconsistent distinct counts, and uint64 saturation. Details: `docs/P10-1080.md`.

Changes and regression tests are committed. Validation is pending; no successful Go test result is claimed.

## P10-1079 — Separate LeftSemi short-circuit observation

Corrected a telemetry ambiguity: candidate-scan observation from any Join kind no longer implies that LeftSemi short-circuit telemetry was measured. Added `ShortCircuitProbeRowsObserved`, merged independently and monotonically, and set it only after a LeftSemi probe scan completes (including observed zero). Cost conversion now uses this dedicated marker. Expanded cost, merge, and all-Join-kind integration regressions. Details: `docs/P10-1079.md`.

Changes are committed. Validation is pending; no successful Go test result is claimed.

## P10-1078 — Nested-loop and hash-join telemetry separation

Added an end-to-end regression for an executed Nested Loop Join. It verifies that actual build/probe and candidate-comparison counters are preserved, while hash-index cardinality and memory counters remain zero. Cost conversion must not misclassify nested-loop execution as an observed hash-build distribution; any cardinality prior for a hypothetical hash alternative remains explicitly heuristic. Details: `docs/P10-1078.md`.

The regression is committed. GitHub Actions result is pending; no local Go test result is claimed.

## P10-1077 — Join short-circuit statistics aggregation

Added a regression for saturating aggregation of `ShortCircuitProbeRows` and monotonic merging of the candidate-scan observation marker. The test verifies uint64 saturation and confirms an empty later delta cannot erase previously observed telemetry. Test/documentation-only; no runtime behavior, API, standard-library, or dependency changes. Details: `docs/P10-1077.md`.

Validation is pending. Recent hosted Actions runs have failed before runner allocation, so no Go test result is claimed.

## P10-1076 — LeftSemi short-circuit telemetry

Added `ShortCircuitProbeRows` to Join operator statistics. The streaming iterator increments it when LeftSemi finds a match and skips the rest of that probe bucket. Cost estimates preserve the count and a separate observation flag. Candidate comparison cost remains based on actual `CandidatePairs`; no extra discount is applied, avoiding double-counting. Tests cover all eight Join kinds and telemetry conversion. Details: `docs/P10-1076.md`.

Tests are committed but not executed because hosted Actions has not allocated runners.

## P10-1075 — Join cardinality prior for missing statistics

Corrected an optimistic cost-model assumption: absent hash distribution counters no longer imply one distinct key per build row. Unknown distributions now use a deterministic square-root distinct-key prior, with explicit `HasObservedBuildDistribution` and `UsedHeuristicCardinality` fields so downstream planning/explain consumers can distinguish measured values from estimates. Observed cardinality counters continue to take precedence. The integer square-root ceiling is division-based and safe at `MaxUint64`. Regression tests cover unknown versus observed distributions and integer boundaries. Details: `docs/P10-1075.md`.

Tests are committed but not executed because hosted Actions fails before runner allocation.

## P10-1074 — Suspended Join close lifecycle

Added regression coverage for explicitly closing a Hash Join while either a semantic composite-key fallback comparison is suspended or a fully constructed output row remains unpublished after cancellation. It verifies release of the probe-key cache and provisional output reservation to their owners, clearing of cached key/equality/probe/output state, exactly-once source close, idempotent repeated Close, and clean EOF without re-entering the source. The existing Close implementation satisfied these assertions, so this pass strengthens lifecycle guarantees without changing runtime behavior. Details: `docs/P10-1074.md`.

Tests are committed but not executed because hosted Actions fails before runner allocation.

## P10-1073 — Make Join telemetry observation explicit

Added `TableOperatorStats.CandidatePairsObserved` so an absent candidate counter is no longer confused with an observed zero. The streaming Join marks the flag only after a probe row's candidate scan completes, preserving correctness across cancellation and retry. Cost estimation now uses actual candidate counts only when explicitly observed. Likewise, row-only planning stats no longer imply that every build row belongs to the composite fallback index; fallback cardinality is inferred only when index telemetry exists. Added tests for unobserved planning inputs and observed all-fallback execution. Details: `docs/P10-1073.md`.

No public execution semantics changed; the stats struct gains an additive diagnostic field. Tests are committed but not executed because hosted Actions fails before runner allocation.

## P10-1072 — Correct observed Join fallback cost accounting

Corrected a cost-model double count: streaming Join's `CandidatePairs` includes every compared candidate, including semantic composite-fallback comparisons. When observed candidate telemetry is available, `EstimateJoinCost` now uses that exact candidate count and disables the synthetic `FallbackRows * ProbeRows` surcharge. The synthetic fallback estimate remains active when no candidate observations exist. Updated operator-statistics expectations and added observed-vs-estimated regression coverage. Details: `docs/P10-1072.md`.

No public API or execution semantics changed. Tests are committed but not executed; hosted Actions continues to fail before runner allocation, so no successful test result is claimed.

## CI execution note — P10-1071

The P10-1070 exact-HEAD workflow failed before runner allocation. The workflow jobs report `runner_id: 0` and no steps; this is infrastructure failure, not a code-level test result. P10-1071 has been committed and its exact-HEAD workflow is pending.

## P10-1071 — Consolidate Join memory-estimate key directories

Refactored `EstimateJoinBuildMemory` to replace three same-key maps (distinct-key set, bucket lengths, bucket capacities) with one per-key directory storing length and simulated capacity. This removes duplicated key-directory storage and separate map lookups while preserving distinct/duplicate counts, max bucket size, key storage, row-slot charges, and capacity-slack calculations. Existing estimator tests cover the preserved accounting behavior. Details: `docs/P10-1071.md`.

Internal optimization only; no public API or dependency changes. No Go test/benchmark/format/vet/race/fuzz success is claimed because no CI runner has executed the workflow.

## CI execution note — P10-1070

P10-1069's exact-HEAD workflow failed all five jobs before runner allocation (`runner_id: 0`, zero steps). P10-1070 has just been committed; its exact-HEAD workflow is pending. No Go test result is inferred.

## P10-1070 — Skip empty composite-key probe caches

Optimized the hash Join probe path: when a composite/unhashable probe key is encountered but the build-side composite fallback index is empty, Join now commits an empty candidate set without reserving or allocating the per-probe key-value and readiness slices. Key extraction and cancellation checks remain in place; non-empty fallback behavior is unchanged. Added a regression asserting no cache, reservation, or retained-byte charge. Details: `docs/P10-1070.md`.

This is a runtime implementation change, with no public API or dependency changes. Validation awaits a functioning Actions runner; formatting, compilation, unit, race, vet, fuzz, and Unicode checks are not claimed as passing.

## CI execution note — P10-1069

The latest P10-1068 workflow completed with failure before runner allocation; its jobs report `runner_id: 0` and zero executed steps. P10-1069 has just been committed and its exact-HEAD workflow is pending. No Go test result is inferred.

## P10-1069 — Scalar null-key Join semantics

Added an M-source `Table.Join` regression that directly asserts `null` keys match `null` keys, duplicate null keys preserve many-to-many multiplicity, and output remains left-major/right-input ordered. It also includes an ordinary scalar key to ensure null matching does not contaminate unrelated keys. Test-only; no runtime/API/dependency changes. Details: `docs/P10-1069.md`.

Validation is pending a functioning runner. Formatting, compilation, unit, race, vet, fuzz, and Unicode checks are not claimed as passing.

## CI execution note — P10-1068

The P10-1067 workflow did not allocate runners: all five jobs failed with `runner_id: 0` and zero executed steps. P10-1068 has just been committed; its exact-HEAD workflow result is pending. No Go validation is claimed.

## P10-1068 — Seeded Join strategy differential matrix

Added twelve reproducible pseudo-random input seeds covering scalar numbers, text, nulls, nested list key values, duplicate distributions, and differing input cardinalities. Each seed compares complete ordered output rows from hash and nested-loop strategies across all eight Join kinds. Failure diagnostics retain the seed and Join kind. Test-only; standard library only. Details: `docs/P10-1068.md`.

Validation remains pending a functioning Actions runner. Formatting, compilation, unit, race, vet, fuzz, and Unicode checks are not claimed as passing.

## CI execution note — P10-1067

The exact-HEAD workflow for the prior main commit reported all five jobs failed before runner allocation: each job had `runner_id: 0` and an empty step list. No Go command ran. This remains an infrastructure/validation blocker; no test result is inferred.

## P10-1067 — Mixed hashable and composite-fallback Join differential coverage

Added an all-Join-kind differential regression comparing hash and nested-loop execution on a single dataset containing scalar hash keys, list-valued fallback keys, duplicates, unmatched keys, and null scalar components. It compares full serialized rows in order, covering multiplicity and left/right projection as well as row counts. Test-only; no runtime/API/dependency changes. Details: `docs/P10-1067.md`.

Validation is pending an Actions runner. Local Go execution is unavailable in this environment. Formatting, compilation, unit, race, vet, fuzz, and Unicode checks are not claimed as passing.

## CI execution note — P10-1066

The workflow for Join key-skew telemetry commit `f2363e9` (run `48052726990`) failed all five jobs before runner allocation. Every job reports `runner_id: 0` and zero executed steps. No formatting, compilation, unit tests, race, vet, fuzz, or Unicode validation ran. P10-1066 remains unverified pending runner availability.

## P10-1066 — Join key-skew estimation and telemetry

Extended `JoinBuildMemoryEstimate` with `HashDuplicateRows` and `MaxHashBucketRows`; streaming Join publishes matching execution counters. Duplicate counts sum across Join instances while maximum bucket length uses max aggregation. Composite fallback rows are excluded. Tests cover unique keys, uniform repetition, a 230-row hot key, mixed fallback data, and stats merge semantics. Details: `docs/P10-1066.md`.

## CI execution note — P10-1065

The workflow for Join hash-cardinality telemetry commit `7b734b3` (run `48052271506`) failed all five jobs before runner allocation. Every job reports `runner_id: 0` and zero executed steps. No formatting, compilation, unit tests, race, vet, fuzz, or Unicode validation ran. P10-1065 remains unverified pending runner availability.

## P10-1065 — Join hash-cardinality execution telemetry

Added `JoinHashDistinctKeys` to Join operator statistics. The counter increments only for newly inserted hashable build keys, excludes composite fallback rows, and is published atomically with successful index construction. Stats aggregation uses saturating arithmetic; aggregate and logical-node snapshots are covered. Regression tests cover 257 rows with eight distinct keys and mixed hash/fallback keys. Details: `docs/P10-1065.md`.

## CI execution note — P10-1064

The workflow for Join hash-cardinality estimate changes `0ec1fff` (run `48051822964`) failed all five jobs before runner allocation. Each job reports `runner_id: 0` and zero executed steps. No formatting, compilation, unit tests, race, vet, fuzz, or Unicode validation ran. P10-1064 remains unverified pending runner availability.

## P10-1064 — Expose Join hash-index cardinality

Added `HashDistinctKeys` to `JoinBuildMemoryEstimate`, reporting unique hashable build keys independently from build rows, bucket entries, and composite fallback rows. Added 257-row high-cardinality, high-duplication, and mixed-key regression cases; each compares runtime index/match-tracking reservations with the estimate and checks cleanup. Details: `docs/P10-1064.md`.

Additional P10-1063 accounting-transfer fix `1bb79b0` was also followed by workflow run `48051137497`; all five jobs again failed before runner allocation (`runner_id: 0`, zero steps). This does not provide a source-code test result.

## CI execution note — P10-1063

The workflow for local streaming Group key-vector accounting `6557066` (run `48051057708`) failed all five jobs before runner allocation. Every job reports `runner_id: 0` and zero executed steps. No formatting, compilation, unit tests, race, vet, fuzz, or Unicode validation ran. P10-1063 remains unverified pending runner availability.

## P10-1063 — Account local streaming group key vectors

The local streaming Group iterator now reserves candidate key vectors before allocation, transfers a boundary candidate's vector into active-group ownership without copying, refunds comparison-only vectors on same-group matches, and includes active/lookahead key storage when rebinding checkpoints to a fresh evaluation context. Added reservation lifecycle coverage and updated retry accounting expectations. Details: `docs/P10-1063.md`.

## CI execution note — P10-1062

The workflow for GroupIncremental key-scratch changes `b3257ca` (run `48050623605`) failed all five jobs before runner allocation. Every job reports `runner_id: 0` and zero executed steps. No formatting, compilation, unit tests, race, vet, fuzz, or Unicode validation ran. P10-1062 remains unverified pending runner availability.

## P10-1062 — Reuse GroupIncremental candidate-key scratch budget

GroupIncremental now reserves each candidate key vector before allocation, refunds it after matching an existing group, or transfers that reservation into the retained descriptor when creating a new group. Added a 1,024-row repeated-key regression under a 1 KiB budget. Details: `docs/P10-1062.md`.

## CI execution note — P10-1061

The workflow for Distinct scratch-refund fix `8437974` (run `48050176504`) failed all five jobs before runner allocation. Each job reports `runner_id: 0` and zero executed steps. No Go formatting, compilation, unit tests, race, vet, fuzz, or Unicode validation ran. P10-1061 remains unverified pending runner availability.

## P10-1061 — Correct Distinct scratch-budget refunds

Corrected the P10-1060 scratch refund to return the full amount originally reserved: max(declared schema width, concrete row field count). This closes a budget leak for records narrower than their declared schema. Added a 1,024-row regression under a 4 KiB budget. Details: `docs/P10-1061.md`.

## CI execution note — P10-1060

The workflow for Distinct scratch-budget runtime commit `5b52183` (run `48049845366`) failed all five jobs before runner allocation. Each job reports `runner_id: 0` and zero executed steps. No formatting, compilation, tests, race, vet, fuzz, or Unicode validation ran. P10-1060 remains unverified pending a functioning runner.

## P10-1060 — Reuse eager Distinct row scratch budget

Distinct now refunds each detached row-field vector reservation immediately after canonical key encoding/fingerprinting instead of accumulating scratch charges across the input scan. Unique-key and composite fallback reservations remain retained for the duration of the operation. Added a 1,024-row all-duplicate regression under a 4 KiB byte budget. Go validation and benchmark measurements remain pending. Details: `docs/P10-1060.md`.

## CI execution note — P10-1059

The workflow for Distinct budgeting runtime commit `c04ac72` (run `48049505229`) again failed all five jobs before runner allocation. Every job reports `runner_id: 0` and an empty `steps` array. No Go formatting, compilation, unit test, race, vet, fuzz, or Unicode command ran. P10-1059 validation remains pending.

## P10-1059 — Incremental eager Distinct index budgeting

Removed eager pre-reservation proportional to total input rows. Distinct now charges scalar hash entries and composite fallback/output entries only when a genuinely new key is retained; per-row field-vector charges and overflow guards remain. Added a 128-row all-duplicate budget regression and a 4,096-row/eight-key benchmark. Go validation and benchmark measurements remain pending. Details: `docs/P10-1059.md`.

## CI execution note — P10-1058

The workflow for runtime commit `155f747` (run `48048866925`) completed with all five jobs failed before runner allocation. Each job reports `runner_id: 0` and an empty `steps` array. No formatter, compiler, test, benchmark, race, vet, fuzz, or Unicode validation result was produced. Source validation remains pending; do not interpret the workflow conclusion as a Go source failure or a pass.

## P10-1058 — Pre-size canonical table key builders

Added a bounded eight-byte-per-component initial capacity estimate to the shared scalar key builder paths used by Distinct, Group, and Join. Added overflow/boundary tests and an allocation-reporting benchmark across key-vector widths 1–32. Encoded key bytes, composite fallback, and lazy evaluation semantics are unchanged. Formatting, Go tests, race, vet, and benchmark measurements remain pending because the hosted Runner has not initialized. Details: `docs/P10-1058.md`.

## CI execution note — P10-1057

The exact benchmark-change push workflow (run `48048536300`, commit `b49782d`) completed with all five jobs marked failed in approximately two seconds. Every job reports an empty `steps` list and runner ID 0, so no workflow command or Go test result is available. Keep formatting, compilation, benchmark, unit tests, race, vet, fuzz, and Unicode validation unverified; this is not evidence of a source-level failure or a pass.

## P10-1057 — Join fallback and selectivity benchmark expansion

Extended `BenchmarkStreamingJoin` with 4,096-row composite high-duplicate fallback and scalar low-selectivity (no-match) cases. Fixtures remain outside timed iterations; Join construction and materialization are measured with allocation reporting. Benchmark execution and Go validation remain pending; no performance claim is made. Details: `docs/P10-1057.md`.

## P10-1056 — Larger Join cardinality benchmark matrix

Extended `BenchmarkStreamingJoin` with 4,096-row scalar unique, scalar high-duplicate, scalar all-duplicate, and composite-fallback workloads. Fixtures remain outside timed iterations; the benchmark reports allocations. This adds larger-scale cardinality coverage for future measured optimization; no runtime behavior changed. Execution and baseline metrics pending. Details: `docs/P10-1056.md`.

## P10-1055 — Right-tail Join reservation release

Added a Right Outer Join regression with an empty probe side and two unmatched build rows. It asserts that build-snapshot and right-match tracking reservations remain alive while the tail is pending, are released immediately when the last tail row is committed (without an extra EOF poll), and do not refund output rows already transferred to the caller. Validation pending. Details: `docs/P10-1055.md`.

## P10-1054 — Incremental Group benchmark coverage

Added allocation-reporting benchmarks for scalar unique/high-duplicate/all-duplicate keys, a larger scalar cardinality, and composite-key fallback distributions. Input construction is excluded from timed iterations so results focus on GroupIncremental execution. Benchmark execution and Go validation remain pending. Details: `docs/P10-1054.md`.

## P10-1053 — Retained reservation transfer/release lifecycle

Added a 128-round concurrent Transfer-versus-Release regression for retained byte reservations. It checks both legal linearization orders, verifies that unrelated charges in origin/destination EvaluationContexts are preserved, and ensures the transferred charge cannot survive terminal Release. Validation pending. Details: `docs/P10-1053.md`.

## CI execution note — P10-1052

The push workflow for commit `99b1eb6` again ended with all five required jobs marked failed. GitHub's job response contains no step details (`steps: null`), so this run does not establish whether formatting or Go tests started. Keep P10-1052 validation pending; do not infer a source-level test failure or a pass from these job conclusions.

## P10-1052 — Lazy thunk memoization across evaluation contexts

Added a regression proving a successfully evaluated thunk is shared across independent EvaluationContexts: a cache reader with an insufficient re-execution budget receives the memoized value without spending bytes or rerunning the evaluator. A canceled cache reader still receives `context.Canceled`, and that caller-local cancellation does not poison the completed thunk. Validation pending. Details: `docs/P10-1052.md`.

## CI execution note — latest retry

The five required checks for commit `6edb504` again completed as failures. As in the earlier runs, no Go test result can be inferred from the check conclusion alone; job logs and step-level diagnostics remain unavailable. The test and validation state therefore remains pending until the workflow reaches executable steps.

## P10-1051 — Retry fused lazy projection with a replacement evaluation context

Added a regression for a lazy projected field that exceeds the first context's byte budget. The fused Project → Filter → Distinct iterator must retain its pending row, accept a replacement context, retry only the failing field thunk, avoid advancing the source twice, and avoid re-running the completed predicate. Validation pending. Details: `docs/P10-1051.md`.

## CI execution note — 2026-12-08

The Actions runs for commits `255d0fb`, `dc8c27d`, and `2da1f5e` report all five jobs failing. Each job starts and completes within approximately two seconds, including the runner-only smoke job; the job-step API returns no steps and the log download endpoint returns `BlobNotFound`. This is consistent with a runner/job initialization failure before workflow steps execute, not evidence of a Go test failure. The exact cause remains unconfirmed because GitHub exposes no step logs. Do not mark formatting, tests, race, vet, fuzz, or Unicode validation as passed until a run actually executes its steps.

## P10-1050 — Check scalar key encoding against semantic equality

Added a pairwise regression matrix comparing canonical scalar encodings with `valuesEqualWithContext`. It verifies that numerically equivalent representations (for example integer `1` and rational `1.0`) share keys, while unequal values across null, logical, number, and text domains never collide. Includes empty strings, embedded NUL, delimiters, and multibyte text. Validation pending. Details: `docs/P10-1050.md`.

## P10-1049 — Verify Group and Distinct share canonical key encoding

Added cross-path regressions proving Group row keys, Distinct record-field keys, and value-vector keys produce identical canonical encodings for null, logical, numeric, and text scalar components. Composite List values consistently opt out of hash indexing and remain on semantic equality paths. The implementation already shares `writeTableValueKey`; this task locks that invariant with tests. Validation pending. Details: `docs/P10-1049.md`.

## P10-1048 — Benchmark Distinct fallback bucket growth

Added allocation-reporting sub-benchmarks for 32, 128, and 256 distinct list-valued candidates sharing one fallback fingerprint. This isolates the semantic equality scan's growth as a bucket becomes larger. Benchmark has not been executed; no performance claim is made. Details: `docs/P10-1048.md`.

## P10-1047 — Verify Distinct reserves working memory before forcing rows

Added a budget-boundary regression with lazy row fields and an observable callback counter. A byte limit one unit below the eager Distinct initial reservation must fail before any field is forced, and the failed operation must leave zero retained bytes. Test-only; no production/API/dependency/StandardLibraryVersion change. Validation has not yet been run. Details: `docs/P10-1047.md`.

## P10-1046 — Prove Distinct fingerprint collisions cannot change results

Added a 96-candidate fallback regression where all unequal list payloads intentionally share one shape fingerprint, followed by a duplicate of the first row. The test checks exact output cardinality and first-seen order, ensuring fingerprint collisions only add semantic comparisons and never suppress unequal values. Test-only; no production/API/dependency/StandardLibraryVersion change. Validation has not yet been run in this session. Details: `docs/P10-1046.md`.

## P10-1045 — Shape-bucket Distinct fallback comparisons

Eager `Table.Distinct` now narrows semantic fallback comparisons using an order-independent fingerprint of record field names and equality-compatible value-kind classes. Record-like values share one class to respect cross-representation structural equality. The fingerprint is only a candidate prefilter; `valuesEqualWithContext` remains authoritative, so collisions can only add comparisons. Fingerprinting does not traverse nested lazy values or tables. Added fingerprint, structural-deduplication, and heterogeneous fallback benchmark coverage. Go formatting, compilation, tests, benchmark, race, and vet have not been run in this session; no performance gain is yet measured. Details: `docs/P10-1045.md`.

## P10-1044 — Verify composite Group key framing

Added a regression proving that distinct multi-component text tuples with ambiguous concatenations (`["a", "bc"]` versus `["ab", "c"]`) receive different encoded keys, and that type tags distinguish text from numeric values. This protects the injective-key assumption used by P10-1043's direct Group index. Removed stale comments from the deleted helper's former location. Go formatting, compilation, tests, benchmark, race, and vet have not been run in this session. Details: `docs/P10-1044.md`.

## P10-1043 — Store one global Group index per encoded key

Global hashable Group now stores `map[string]int` rather than `map[string][]int`. Since the supported scalar key encoding is type-tagged, byte-length-prefixed, and canonical for rational numbers, each encoded key identifies one exact tuple. The lookup avoids per-key candidate slices, repeated field reads, and redundant semantic comparisons. Composite fallback and custom-comparer behavior remain unchanged. The obsolete comparison helper was removed. Existing repeated-key/order and fallback evaluation-order tests plus the Group allocation benchmark cover the path. Go formatting, compilation, tests, benchmark, race, and vet have not been run in this session. Details: `docs/P10-1043.md`.

## P10-1042 — Encode Distinct keys directly from record fields

Eager `Table.Distinct` now serializes hashable keys directly from the detached `[]RecordField` returned by `FieldsWithContext`, eliminating the additional per-row `[]Value` allocation and copy. The existing key encoder, semantic fallback equality, and first-seen output order are retained. Added a differential encoding test and a 1,024-row repeated-key allocation benchmark. Go formatting, compilation, tests, benchmark, race, and vet have not been run in this session; performance impact remains unmeasured. Details: `docs/P10-1042.md`.

## P10-1041 — Reduce temporary key vectors in global Group

Global hashable grouping now encodes keys directly from row fields. Rows joining an existing group no longer allocate a temporary `[]Value` key vector; new groups still retain one vector as required. The encoded key is reused during hash-directory insertion. Composite fallback preserves the prior behavior of evaluating every key field once, while Join retains its own short-circuit behavior. Added repeated-key/order coverage, a lazy fallback evaluation-order regression, and an allocation benchmark. Go formatting, compilation, tests, benchmark, race, and vet have not been run in this session; performance improvement is not yet measured. Details: `docs/P10-1041.md`.

## P10-1040 — Encode rational Join keys without RatString temporaries

Production optimization: numeric join-key components now use `big.Int.Append` to encode numerator and (for non-integers) denominator directly into a local byte buffer, rather than calling `big.Rat.RatString` to create intermediate strings. The canonical integer/fraction representation and existing key framing are preserved. Added positive and negative rational format cases and included a fraction in the allocation benchmark. Go execution is unavailable in this session; formatting, compilation, tests, benchmark, race, and vet remain unverified. Allocation improvement is not yet measured. Details: `docs/P10-1040.md`.

## P10-1039 — Reduce temporary allocations in Join key encoding

Production optimization: `writeTableValueKey` now writes the decimal byte-length prefix through `strconv.AppendInt` into a fixed local buffer instead of allocating an `strconv.Itoa` result string for every key component. The encoded format and composite fallback semantics remain unchanged. Added exact-format regression coverage for scalar kinds, empty/delimiter text, and multibyte UTF-8, plus an allocation-reporting microbenchmark. Go execution is unavailable in this session; formatting, compilation, tests, benchmark, race, and vet remain unverified. Details: `docs/P10-1039.md`.

## P10-1038 — Differential Join oracle and composite-key arity benchmarks

Added a deterministic 73-by-61 inner-join regression that compares the full pair sequence with an independent left-major nested-loop oracle, checking duplicate multiplicity and stable ordering. Added allocation-reporting benchmarks for composite-key arities 1, 2, 4, and 8 at 512 rows per side. This round intentionally establishes a reproducible semantic/performance baseline before changing the sensitive Join execution path. Go execution is unavailable in this session; gofmt, compilation, tests, benchmarks, race, and vet remain unverified. Details: `docs/P10-1038.md`.

## P10-1037 — Differentially verify stable multi-key Table.Sort

Added a deterministic 127-row generated-input regression that compares `Table.SortBy` with an independent stable insertion-sort oracle for ascending primary and descending secondary keys, including duplicate-key stability. Added allocation-reporting benchmarks for 128, 1,024, and 8,192 materialized rows. Dependency-free. Go execution is unavailable in this session; gofmt, compilation, focused tests, benchmarks, race, and vet remain unverified. Details: `docs/P10-1037.md`.

## P10-1036 — Consolidate Table.Sort key storage

Replaced one `[]Value` allocation per source row with a single contiguous key-value backing slice. Ranked rows now retain fixed-width views into that storage. Added a native-int size guard and a multi-criterion stable-order regression. Existing byte-budget reservation remains based on the same aggregate number of key slots. Production change and regression test are committed; Go compiler/test, race, and vet results remain unavailable in this environment. Details: `docs/P10-1036.md`.

## P10-984 — Distinct terminal comparer error after budget handoff

Added a three-way regression for ordinary Distinct and both fused Filter/Project/Distinct orders. A first unique row retains fallback-index budget under one EvaluationContext; the next call transfers ownership to a second context, then the comparer returns a terminal sentinel error. Assertions cover error identity, complete release from both contexts, clearing of retained Distinct state, exactly-once callbacks/source reads, and safe Close after terminal cleanup. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-984.md`.
- Go compiler/test, race, and vet results remain unavailable in this environment.

## P10-983 — Distinct fallback budget refund after context handoff and Close

Added ordinary Distinct and both fused execution orders. Each retains fallback entries, fails a growth reservation, transfers the retained balance to an exact-size new EvaluationContext, fails growth again, then explicitly closes twice. Assertions verify old/new owner charges, complete refund to the latest owner, and clearing of retained fallback/pending state. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-983.md`.
- Go compiler/test, race, and vet results remain unavailable in this environment.

## P10-982 — Fused Distinct fallback growth retry

Added both fused Filter/Project/Distinct orderings for a third fallback-index entry whose growth reservation fails by one byte. The regression verifies unchanged fallback contents/index/cursor/pending candidate, exactly-once predicate/comparer/source work, successful retry under a new context without re-comparison, retained-budget transfer, and complete EOF release. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-982.md`.
- Go compiler/test, race, and vet results remain unavailable in this environment.

## P10-981 — Fused comparer retry across retained-budget transfer failure

Added both fused Filter/Project/Distinct orderings for a candidate whose comparer first returns a transient cancellation, followed by a failed retained-index budget transfer to an undersized EvaluationContext, then a successful retry under a healthy budget. Assertions cover callback/source exactly-once behavior, atomic budget ownership on failure, duplicate suppression, and stale-owner release. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-981.md`.
- Go compiler/test, race, and vet results remain unavailable in this environment.

## P10-980 — Alternate fused Distinct comparer error and cancellation

Added both fused Filter/Project/Distinct orderings for a candidate whose custom comparer first returns a transient error, then successfully classifies it as duplicate while canceling the host context. A healthy retry must commit the cached decision without replaying the Filter predicate, comparer, or source read, then emit the next unique row. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-980.md`.
- Go compiler/test, race, and vet results remain unavailable; previous Actions failures occurred before runner steps started.

## P10-979 — Commit fused Distinct comparer decisions across cancellation

Added both fused Filter/Project/Distinct orderings for a custom comparer that successfully identifies a duplicate and cancels the host context before the decision is committed. A healthy retry must commit the cached duplicate decision without replaying Filter, comparer, or source read, then emit the next unique row. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-979.md`.
- Go tests/race/vet remain unverified; prior Actions runs failed before runner allocation with zero steps.

## P10-978 — Filter-to-Distinct comparer retry boundary

Added fused Project → Filter → Distinct and Filter → Project → Distinct regressions for a transient custom-comparer error after Filter has completed. Retry must retain the candidate, avoid replaying the Filter predicate or source read, suppress a duplicate, and emit the next unique row. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-978.md`.
- Validation remains blocked before runner allocation; no Go compiler/test result is available.

## P10-977 — Fused Filter recovery across mixed interruption types

Added fused Project → Filter → Distinct and Filter → Project → Distinct regressions combining a transient predicate error with a later successful predicate that cancels its host context. Both retries must preserve the pending source row and completed-stage cursor; callbacks already committed must not replay, and the row must eventually emit exactly once. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-977.md`.
- Validation remains blocked before runner allocation; no Go compiler/test result is available.

## P10-976 — Three-stage Filter recovery across repeated cancellation

Added a fused-versus-nested three-predicate regression. Each successful predicate cancels its consumer context; retries with fresh EvaluationContexts must resume at the next stage, retain the single source row, execute each callback exactly once, emit the row, and reach clean EOF. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-976.md`.
- Validation remains blocked before runner allocation; no local Go test result is available.

## P10-975 — Commit rejected Filter predicates across cancellation

Added a fused-versus-nested regression where a predicate rejects a row while canceling the active context. A fresh-context retry must advance to the next row without replaying the rejected row or invoking later predicates under cancellation. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-975.md`.
- Validation blocked: exact-HEAD Actions run `48019378699` failed all five jobs before runner allocation; every job has zero steps and no Go compiler/test output. Local gofmt and Go tests have not been run.

## P10-974 — Filter fusion cancellation commit boundary

Added a differential test for fused and nested-unfused filters when a predicate successfully returns while canceling the active host context. It verifies that later predicates wait for a healthy retry and completed callback side effects are not replayed. Reviewed Distinct's pending-decision state machine; no production defect was established, so this increment is test-focused. Details: `docs/P10-974.md`.
- Validation pending: gofmt and Go tests have not been run in this environment.

## P10-973 — Fused filter error-semantic differential

Added a differential regression that runs the same two-stage predicate pipeline through fused and nested-unfused iterators. It checks callback errors and non-logical predicate results, requiring identical errors and stage-local row numbering even when the first predicate rejects an earlier row. This increment adds regression coverage without changing production runtime behavior. Details: `docs/P10-973.md`.
- Validation pending: gofmt and Go tests have not been run in this environment.

## P10-972 — Differential callback budget regression

Extended the Distinct-fused callback budget regression to include the ordinary unfused Filter iterator as a baseline. All three paths must reject a zero-byte callback argument budget without invoking the predicate, then resume successfully with a fresh sufficient budget and invoke it exactly once. Also aligned the test fixture with the shared retry-function helper. Details: `docs/P10-972.md`.
- Validation pending: gofmt and Go tests have not been run in this environment.

## P10-971 — Align callback argument budgets in Distinct fusion

Corrected the two Distinct-fused filter stages to invoke predicates through `invokeHostFunctionWithBudgetedArg`, matching ordinary and non-Distinct fused SelectRows behavior. Added retry coverage proving that insufficient byte budget prevents callback invocation, while a later retry with a sufficient budget processes the retained row exactly once. Details: `docs/P10-971.md`.
- Validation pending: gofmt, focused runtime tests, race tests, and full suite have not been run in this environment.

## P10-970 — Unify lazy projection across ordinary and fused paths

Added shared `projectLazyRecord` logic and applied it to ordinary SelectColumns plus fused Project → Filter and Filter → Project iterators. LazyRecord projections now retain selected field thunks; predicates force only fields they read, and Filter → Project still evaluates predicates against the full source row. Updated fused regression coverage for deferred field evaluation and retry after a field-budget failure. Extended the same helper to Project → Filter → Distinct and Filter → Project → Distinct; added coverage that distinct keys can be forced without evaluating unrelated output fields. Details: `docs/P10-970.md`.
- Validation pending: gofmt, focused runtime tests, race tests, and full suite have not been run in this environment.

## P10-969 — Preserve lazy fields through SelectColumns

Updated the ordinary `SelectColumnsLazy` iterator to build lazy projected records by reusing selected field thunks instead of forcing them during row production. Materialized records keep their prior path. Added coverage for schema visibility, selected-field-only evaluation, and omitted-field non-evaluation. Fused Project/Filter/Distinct iterators remain a separate follow-up. Details: `docs/P10-969.md`.
- Validation pending: gofmt, focused projection/rename tests, runtime race tests, and the full Go suite have not been run in this environment.

## P10-968 — Compose adjacent lazy rename stages

Changed `RenameColumnsLazy` to resolve output fields to the nearest non-rename source and execute one composed transformation. The composed path preserves schema order, maps final names to physical source fields, reuses lazy thunks, and retains non-rename semantic barriers. Added chained-rename regression coverage for source resolution, single source opening, and deferred field evaluation. Details: `docs/P10-968.md`.
- Validation pending: gofmt, focused projection/rename tests, runtime race tests, and the full Go suite have not been run in this environment.

## P10-967 — Preserve lazy fields through Table.RenameColumns

Fixed `RenameColumnsLazy` so lazy-record rows are renamed by reusing their field thunks instead of calling `FieldsWithContext` and forcing every field. Materialized records retain their existing reconstruction path. Added a regression test proving row advancement is non-forcing and each requested renamed/unchanged field evaluates once. Details: `docs/P10-967.md`.
- Validation pending: gofmt and Go tests have not been run in this environment; run the focused projection/rename tests, runtime race tests, and full suite before treating the change as validated.

## P10-966 — Fuzz plan JSON round-trips and deterministic IDs

Extended the bounded Table plan clone fuzz campaign to verify JSON marshal/unmarshal structural preservation and deterministic path-derived node IDs across independent copies. Existing checks for deep metadata ownership and capacity-clipped ranges remain. No runtime/API behavior change. Details: `docs/P10-966.md`.
- Validation pending: gofmt, focused clone tests, 60-second fuzz campaign, race, and vet have not been run. Confirm exact-HEAD CI execution before marking validated.

## P10-965 — Fuzz Table plan clone ownership and range invariants

Added a bounded fuzz target for `cloneTablePlanNode`. Generated trees vary branching, depth, output columns, and nested lineage metadata. Each input checks structural equivalence, capacity-clipped child/metadata ranges, and bidirectional mutation isolation between source and clone. Standard-library-only; no runtime/API behavior change. Details: `docs/P10-965.md`.
- Validation pending: gofmt, focused clone tests, 60-second fuzz campaign, race, and vet have not been run. Exact-HEAD Actions run for the code commit failed; inspect job logs before drawing conclusions. No successful Go test result is available.

## P10-942 — Validate deep plan JSON and add traversal benchmarks

Added a deep JSON round-trip regression for a 1,200-edge Table plan and allocation-reporting benchmarks for Plan, Explain, and JSON serialization at 256 edges. The test checks the decoded plan's depth and deterministic leaf ID. No benchmark numbers are claimed until execution is available. Details: `docs/P10-942.md`.
- Validation pending: local Go tests, benchmarks, gofmt, race, and vet have not been run.

## P10-941 — Make live plan construction and rendering iterative

Live Table plan construction now uses an explicit work stack, preserving live-source and detached-snapshot ordering. Explain and ExplainAnalyze also render with iterative preorder traversal. A 1,200-edge live Table chain regression covers plan construction and both text renderers. Standard-library JSON encoding remains a separate validation boundary. Details: `docs/P10-941.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run.

## P10-940 — Make plan cloning and node ID assignment iterative

Detached TablePlanNode cloning and deterministic ID assignment now use explicit stacks rather than recursive descent. The regression constructs a 2,048-edge tree and checks traversal depth, leaf IDs, and deep metadata isolation. Live Table-to-plan construction and Explain rendering remain follow-up stack-safety work. Details: `docs/P10-940.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run.

## P10-939 — Reduce repeated plan construction in Table.Combine lineage

Table.Combine now computes each input's root plan operation once and reuses it across output-column lineage construction, avoiding repeated full plan-tree traversal for every column. Live input references remain because Combine is lazy. Added regression coverage for ordered multi-input lineage and snapshot stability. Details: `docs/P10-939.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run.

## P10-938 — Verify lazy execution edges across eager snapshot boundaries

Audited the remaining live planSources references. They belong to lazy operators whose iterator factories still read their source tables, including lazy Rename/Select/TransformColumns, AddIndexColumn, Combine, and standard-library column adapters. Kept these execution edges intact and added a regression proving a lazy AddIndexColumn can execute over a Materialize result whose own plan source is detached. Details: `docs/P10-938.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run; recent CI runs fail before runner steps.

## P10-937 — Detach eager operator plan inputs

Eager NestedJoin, Group, RenameColumns, and SelectColumns now retain detached explain-plan snapshots rather than live source Table pointers. Lazy Rename/Select execution edges remain intact because they are required to produce rows. Added a regression test covering all four eager operators and verifying NestedJoin input order and Group provenance. Details: `docs/P10-937.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. CI must execute on the exact revision before claiming validation.

## P10-936 — Detach materialized table plan metadata

The shared materialization path now snapshots source explain-plan metadata into detached plan nodes instead of retaining the source Table in `planSources`. This covers eager Buffer, Materialize, and eager operators using the common materializer. `Table.clone` deep-copies detached plan nodes and column lineage. Added regressions for source pointer release, preserved nested plans, and clone/Plan mutation isolation. Details: `docs/P10-936.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. GitHub Actions runner allocation remains blocked; no source test result is available.

## P10-935 — Detach delayed Buffer plan metadata from source tables

Delayed Buffer now snapshots the source's explain-plan tree into detached metadata rather than retaining the source Table through `planSources`. Plan rendering remains compatible, including nested source nodes, and each public Plan call deep-clones stored nodes to preserve snapshot isolation. Added regressions for source-pointer detachment, nested plan visibility, and mutation isolation. Details: `docs/P10-935.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. GitHub Actions remains blocked before runner allocation; no source test result is available.

## P10-934 — Delayed Buffer multi-reader close isolation

Fixed the early-Close regression so it checks the released state pointer without dereferencing it. Added a two-reader lifecycle test proving that readers release their own source references independently, closing one reader does not invalidate the table-owned snapshot or another reader, and closing all cursors does not mutate shared state. Details: `docs/P10-934.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. The latest Actions run failed before runner allocation with zero executed steps; no source test result is available.

## P10-933 — Release delayed Buffer source graph after publication

Delayed `Table.Buffer` now drops the private snapshot's source-provenance edge after successful materialization. Each reader also releases its original source-table pointer once it observes the shared snapshot; Close releases both the source pointer and that reader's shared-state reference, including before first read. Cancellation/transient failures preserve retryability, and the original source lineage remains unchanged. Added regression coverage for publication, retry, and early Close. Details: `docs/P10-933.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. Recent GitHub Actions runs fail before runner allocation with empty step lists/no logs; no source test result is available.

## P10-931 — Release consumed right-tail build rows

Right-tail Join processing now clears each build-snapshot row and its match bit immediately after the tail position is committed, while retaining future rows and any pending row across cancellation/budget retry. Once the final tail position commits, the iterator drops the complete right-side snapshot reference (including schema metadata) and releases materialization/match-tracking reservations; emitted Right Semi/Anti values retain independent output ownership. Added per-row/final-release regression coverage. Details: `docs/P10-931.md`. A follow-up also drops `rightRows` after final-tail commit, releasing the retained schema reference.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. GitHub Actions run #17066 was retried; all five jobs again failed before runner allocation (empty step lists/no logs). No source test result is available. Run #17073 was also retried; all five jobs again failed before runner allocation (empty step lists/no logs).

## P10-930 — Release join lookup state at probe EOF

At durable probe EOF, streaming joins now release hash/fallback indexes, key plans, cached comparison state, and the last probe row. Hash/fallback index memory accounting is separated from the right-match bitmap accounting, allowing lookup memory to be refunded while the right-tail bitmap remains live. Right Anti/Semi also discard the left schema; Right Outer/Full Outer retain it for null synthesis. Added a lifecycle/budget regression test. Details: `docs/P10-930.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. GitHub Actions run #17058 failed in all five jobs before runner allocation (empty step lists/no logs); retry requested. No source test result is available.

## P10-929 — Release streaming join probe source at EOF

Streaming joins now detach and close the left/probe iterator immediately when its durable EOF is observed, including join kinds that still need to emit a right-side tail. Cancellation after EOF resumes from the saved checkpoint without re-reading the source. Probe close failures are terminal/replayed, and the detached iterator is not closed twice. Updated cancellation regression and added close-error replay coverage. Details: `docs/P10-929.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. GitHub Actions run #17051 was retried; all five jobs again failed before runner allocation with empty step lists and no logs.

## P10-928 — Release consumed Table.Combine inputs incrementally

Table.Combine now clears each input Table slot immediately after that input iterator reaches EOF and is closed, rather than retaining all earlier input Tables until the combined stream ends. The active/future inputs remain available; final Close still clears the slice. Added a two-input regression proving early input release, active input retention, and final cleanup. Details: `docs/P10-928.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. GitHub Actions run #17044 was retried; all five jobs again failed before runner allocation with empty step lists and no logs.

## P10-927 — Release slice-backed table rows after final yield

The materialized slice-backed TableRowIterator now clears its source slice immediately after copying the final row into the returned Value, rather than retaining the entire row graph until an extra EOF probe or Close. Added a regression covering nested final-row values, immediate release, stable returned Value, and clean subsequent EOF. ListIterator already released its source on EOF/Close and was left unchanged. Details: `docs/P10-927.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. GitHub Actions run #17037 was retried; all five jobs again failed before runner assignment with empty step lists and no logs.

## P10-926 — Release Record.ToTable source after traversal

Fixed a retained-reference lifecycle gap in the lazy Record.ToTable row iterator: explicit Close and clean EOF now clear the source Record Value, releasing its nested List/Record/Table graph instead of retaining it for the iterator's remaining lifetime. Added regressions for explicit Close, EOF, and repeated reads after EOF. Details: `docs/P10-926.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. GitHub Actions run #17031 was retried; all five jobs again failed before runner assignment with empty step lists and no logs.

## P10-926 — Release Record.ToTable source after traversal

Fixed a retained-reference lifecycle gap in the lazy Record.ToTable row iterator: explicit Close and clean EOF now clear the source Record Value, releasing its nested List/Record/Table graph instead of retaining it for the iterator's remaining lifetime. Added regressions for explicit Close, EOF, and repeated reads after EOF. No public API or M semantics change is intended.
- Validation pending: local Go tests, gofmt, race, and vet have not been run; check GitHub Actions for the exact test commit.

## P10-925 — Record/Table conversion failure ownership

Added regressions for Record.FromTable's transactional output ownership: duplicate field names after a staged prefix, upstream Close failure aggregation, exactly-once source cleanup, rollback after a materialized-path missing Value error, and retained-byte charging after successful publication. The missing-Value case uses a lazy source so malformed rows reach the conversion boundary rather than being normalized by the Table constructor. Details: `docs/P10-925.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. GitHub Actions run #17025 was retried; all five jobs again failed before runner assignment with empty step lists and no logs.

## P10-924 — ToRecords public snapshot-isolation regression

Added a focused ownership-boundary matrix around the P10-923 eager row-slice sharing optimization. It verifies that internal ToRecords storage is shared while Value.List, Table.Rows, ListValue, TableValue, and Value.Table retain detached public snapshots; also covers empty and nil-table results. Details: `docs/P10-924.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run. GitHub Actions run #17017 was retried; all five jobs failed before runner assignment with empty step lists and no logs, so no Go validation result is available.

## P10-923 — eager ToRecords row-storage sharing

Removed an avoidable full row-slice copy in `Table.ToRecords()`. Added internal `listValueOwned` to share the immutable table row backing array while preserving defensive copies in public `ListValue` and `Value.List()`. Added `TestTableToRecordsSharesImmutableRowsWithoutCopying`. Details: `docs/P10-923.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run.

## P10-922 — nested table ownership transfer

Found and fixed an avoidable unbudgeted clone: internal NestedJoin and Group paths wrapped freshly constructed nested tables with public `TableValue`, copying schema/row backing slices despite having exclusive ownership. Added internal `tableValueOwned` and used it in NestedJoin (including right-only rows) and Group. Public `TableValue` and `Value.Table()` snapshot semantics remain defensive. Added tests for ownership transfer and preservation of public snapshot isolation. Details: `docs/P10-922.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run.

## P10-921 — nested immutable values in table constructors

Added a FromRows/FromColumns regression matrix using nested List → Record → Text cells. It verifies nested values survive construction and budgets charge only newly allocated table row/record containers, not pre-existing immutable payloads. FromColumns staging is also covered through successful release before publication. No production change was necessary. Details: `docs/P10-921.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run.

## P10-920 — nested immutable values in eager table projections

Added regression coverage for nested List/Record/Text values flowing through `Table.ToRows` and `Table.ToColumns`. Tests verify nested values remain intact and that budgets charge newly allocated output containers without recursively double-charging immutable payloads already owned by the input snapshot. Existing shallow-copy behavior is correct; no production change was needed. Details: `docs/P10-920.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run.

## P10-919 — combined iterator-error rollback for eager conversions

Added a three-way regression matrix for `Table.ToRows`, `Table.ToColumns`, and `Table.ToList` when both iterator read and close fail. It verifies both errors survive, no partial result is published, Close runs once, and schema/output budget reservations fully roll back. Existing production cleanup already meets this contract. Details: `docs/P10-919.md`.
- Validation pending: local Go tests, gofmt, race, and vet have not been run.

## P10-918 — concurrent reservation ownership transitions

Added race regression tests for Transfer vs Release and Detach vs Release on the same retained-byte token. Tests verify closed-token state, absence of leaked ownership, and the two valid Detach/Release budget outcomes. No production change was necessary. Details: `docs/P10-918.md`.
- Validation is pending; local Go tests, race detector, gofmt, and vet have not been run.

## P10-917 — failed reservation transfer rollback guarantees

Added regression coverage for failed retained-byte reservation transfers. Both failed initial transfer and failed subsequent transfer must preserve the current owner, token balance, unrelated charges, and destination balance; the token remains releasable and reusable after a failed attempt. Existing production logic already implements destination-first transactional transfer, so this step is test-only. Details: `docs/P10-917.md`.
- Validation remains pending; CI runner execution is unreliable and local Go tests, gofmt, race, and vet have not been run.

## P10-916 — materialized Table.ToColumns capacity contract

Audited and regression-tested the existing exact-capacity materialized `Table.ToColumns` implementation. Added populated-table checks for exact per-column capacities and atomic reservation accounting, plus an empty-table check for schema preservation and zero-capacity inner slices. Details: `docs/P10-916.md`.
- Validation remains pending: GitHub Actions jobs fail before runner assignment with empty step lists; local Go tests, gofmt, race, and vet have not been run.

## P10-915 — exact-capacity materialized Table.ToList output

Optimized `Table.ToList` to reserve and allocate the exact outer result-list capacity for plain materialized tables. Lazy/operator-backed sources retain incremental growth. Added regression coverage for values, exact capacity, and retained-byte accounting. Details: `docs/P10-915.md`.
- Validation remains pending: CI jobs currently fail before runner assignment with empty step lists; local Go tests, gofmt, race, and vet have not been run.

## P10-914 — exact-capacity materialized Table.ToRows output

Optimized the eager `Table.ToRows` path for plain materialized tables: reserve the exact outer result-slice capacity before allocation and avoid geometric growth. Lazy/operator-backed sources retain capacity-aware incremental growth. Added a regression for output values, exact capacity, and retained-byte accounting. Details: `docs/P10-914.md`.
- GitHub Actions was triggered on the test commit, but all five jobs failed within 2–3 seconds with empty step lists and no runner assignment; this does not validate or diagnose the Go tests. Local Go tests were not run.

## P10-913 — known-length list materialization

Optimized `Value.ListWithContext`: known-length lists now reserve and allocate the exact final output capacity once, while dynamic generators retain incremental budgeted growth. Added a regression covering exact capacity and rejection before allocation when the byte budget is one byte short. Details: `docs/P10-913.md`.
- Local Go tests were not run; verify CI on exact final HEAD.

## P10-912 — exact-capacity table construction

Fixed `Table.FromList` result storage: reserve the complete known row-slot count before allocating and use exact capacity instead of geometric append growth. Confirmed `Table.FromRows` and `Table.FromColumns` already allocate exact-capacity row slices. Added capacity regression tests for FromList and FromRows. Details: `docs/P10-912.md`.
- Local Go tests were not run; verify CI on exact final HEAD.

## P10-911 — Table.ToList retained-capacity accounting

Fixed `Table.ToList` to explicitly grow and budget the result-list backing capacity, reserving before allocation and releasing superseded capacity after copying. Added a lazy three-row regression that checks capacity-four accounting, output values, and iterator cleanup. Details: `docs/P10-911.md`.
- Local Go tests were not run; verify CI on exact final HEAD.

## P10-910 — Table.ToRows retained-capacity accounting

Fixed `Table.ToRows` to reserve its actual outer result-slice capacity before allocation and release superseded capacity reservations after growth. Added a lazy three-row regression that verifies capacity-four accounting and iterator cleanup. Details: `docs/P10-910.md`.
- Local Go tests were not run; check CI on the exact final HEAD.

## P10-909 — Retry Table.FromRecords after pre-cancellation

Fixed `recordsTableIterator.Next` so a host context canceled before the read returns cancellation without terminally closing the iterator, advancing the list, or invoking its source. Added a generated-list regression proving that a healthy retry on the same iterator returns the first row. Details: `docs/P10-909.md`.
- Local Go tests were not run. GitHub Actions jobs currently fail without steps/log blobs; verify on exact HEAD.

## P10-908 — Stable terminal results for Table.Column

Fixed terminal-state precedence in the lazy Table.Column list adapter. Once an adapter reaches permanent failure or clean EOF, later caller cancellation no longer masks that stable result; live adapters still reject pre-canceled reads before source acquisition. Added regressions for terminal error and EOF stability. Details: `docs/P10-908.md`.
- Local Go tests were not run. The prior Actions run exposed failed jobs with empty step lists; verify CI on the current HEAD.

## P10-907 — Table.Column cancellation test contract alignment

Corrected two lifecycle tests made inconsistent by P10-906. Pre-canceled requests now assert zero source acquisition and successful later retry; the close-failure case now cancels during the opened iterator's Next call, preserving coverage of in-flight cleanup and terminal close failure. Test-only correction. Details: `docs/P10-907.md`.
- Local Go tests were not run. Verify CI against final HEAD.

## P10-906 — Pre-canceled Table.Column source-open boundary

Fixed `tableColumnListState.next` to check the consumer context before calling the table iterator factory. A pre-canceled column read no longer opens a source only to close it on the first Next; cancellation remains retryable. Added `TestTableColumnListDoesNotOpenSourceForPreCanceledContext` to assert zero factory calls and a successful later retry. Production + regression test. Details: `docs/P10-906.md`.
- Local Go tests were not run. The preceding exact-HEAD Actions run failed all jobs within seconds with empty step lists and unavailable logs; this is not enough evidence to attribute failure to source tests. Recheck the final HEAD.

## P10-905 — Predicate skip terminal cursor cleanup

Added regression coverage for predicate-based `List.Skip` and `List.RemoveFirstN`: all-skipped early EOF and permanent source failure release both source and adapter producers; permanent failures remain replayable and do not invoke the predicate when source retrieval fails. Test-only; no runtime/API/dependency/StandardLibraryVersion change. Details: `docs/P10-905.md`.
- Go tests were not run locally. Verify CI on the final exact HEAD.

## P10-904 — Counted skip terminal cursor cleanup

Added lifecycle regression coverage for fixed-count `List.Skip` and `List.RemoveFirstN`: early EOF while skipping and permanent source failure must release both source and adapter producers, while the original retry tests preserve transient-failure recovery. Test-only; no runtime/API/dependency/StandardLibraryVersion change. Details: `docs/P10-904.md`.
- Go tests were not run locally. Verify the exact-HEAD GitHub Actions result before marking these tests green.

## P10-903 — Counted prefix terminal cursor cleanup

Extended the `List.FirstN`/`List.Take` counted-prefix lifecycle matrix with early source EOF and permanent source failure. Both terminal paths must release the adapter ListIterator and source producer; permanent errors must remain replayable, while transient failures retain the cursor for retry. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-903.md`.
- Go tests were not run locally in this session. Require a green exact-HEAD CI run before treating the new assertions as verified.

## P10-863 follow-up — reservation-before-traversal and constructor coverage

The nested type graph walk now acquires budget incrementally before growing its work stack or visited set, and typed schema extraction reserves its outer slots and each nested graph before allocating/cloning the TableColumn slice. The same graph-aware snapshot accounting now covers eager table constructors and Table.Materialize, while temporary lookup-index charges remain column-slot-only. Tests cover both constructor variants and materialization rollback in addition to shared/recursive graph accounting. Exact-HEAD Go validation remains pending.

## P10-863 — Nested semantic type graph budgeting

Replaced per-column-only typed-schema accounting with a deterministic logical estimate of nested semantic type graphs. The iterative estimator handles shared pointer subgraphs and recursive pointer graphs, checks cancellation and overflow, and is used to reserve staging before typed schema allocations. Table.FromRecords now accounts for nested type graphs in each of its three retained schema snapshots. Added graph-size, sharing, recursion, insufficient-budget, and rollback tests. Go tests, gofmt, race, and vet remain pending.

## P10-862 — Deep schema type isolation and single-pass snapshot cloning

Typed table schema extraction now reads the immutable graph already owned by TypeValue and clones each field type only once into the published TableColumn schema, avoiding the previous whole-graph TypeInfo clone plus per-field clone. Cancellation is checked between fields, with transaction rollback on cancellation. Added nested type-graph isolation tests for NewTable, Columns, Table.clone, FromRecords and TypeValue schema extraction, plus cancellation rollback coverage. Go tests, gofmt, race, and vet remain pending.

## P10-861 — Constructor rollback reuse and retry safety

Added same-EvaluationContext retry regressions for FromRows, FromColumns, and Table.FromRecords. Each test first forces schema validation failure, asserts constructor-owned byte reservations return to zero, then retries with a valid schema on the same context. This distinguishes temporary constructor ownership from input Value storage and successfully published Table storage. Go test, gofmt, race, and vet remain pending.

## P10-860 — Indexed schema-name parsing and transactional staging

Replaced the FromRows/FromColumns schema-name `textList` materialization with indexed traversal. The old path created a temporary `[]Value` and `[]string` outside the constructor reservation; the new path reserves the owned TableColumn staging before allocation and reads each name with ListItem while checking cancellation and row-work budget. Unknown-length generated schema lists reuse the work charged during length discovery instead of charging cached reads twice. Added malformed-name rollback coverage for both constructors. Go test, gofmt, race, and vet remain pending.

## P10-859 — Transactional schema argument staging

FromRows and FromColumns now build typed or name-list schemas under their constructor reservation, charge the TableColumn staging slice before allocation, and refund that staging charge after the normalized Table has published its own schema snapshots. The standalone type-schema helper retains its detached reservation contract. Table.FromRecords explicit-name construction now refunds its wrapper's temporary schema slice after the inner lazy table publishes retained copies. Added rollback tests for typed schema mismatches, exact retained-budget checks for successful FromRows/FromColumns staging release, and a FromRecords staging release test. Go test, gofmt, race, and vet remain pending.

## P10-858 — Transactional materialized and FromRecords construction

`newTableWithContext` now owns schema, row, normalized-record, and staging charges through one retained reservation. Failures roll back all constructor-owned charges, and per-row Value staging is released immediately after normalized Record materialization. `TableFromRecordsValueWithOptions` reserves explicit schema before allocating it; the FromRecords builder owns inferred and retained schema reservations until `NewLazyTable` succeeds. Moved reservation-aware size/slot helpers into the shared reservation module. Added regressions for late validation rollback, invalid explicit schema rollback, and exact peak-versus-retained staging budgets. Go test, gofmt, race, and vet remain pending.

## P10-857 — Transactional Table.FromRows and Table.FromColumns

Table.FromRows and Table.FromColumns now own staging/output byte charges through constructor-scoped retained reservations. Failed construction releases all partial charges; successful construction detaches only after normalized table validation succeeds. FromColumns staging charges are released after output rows are materialized. Added late-row/schema rollback regressions and updated exact successful budget expectations. Go test, gofmt, race, and vet remain pending.

## P10-856 — Transactional Table.FromList output ownership

Table.FromList now owns all output-related byte reservations through one constructor-scoped retainedByteReservation. Per-row CSV staging bytes are still refunded immediately after the row is materialized, while retained split text and output row/nested-list storage remain in the transaction. Any later failure rolls back all prior rows; the token is detached only after table construction succeeds. The normalized table adoption helper now also owns schema lookup, schema snapshot, and validation bitmap charges transactionally, rolling them back after late validation failures. Added regressions for a second-row budget failure, malformed later CSV, bitmap budget rejection, and unknown-column validation rollback. Go test, gofmt, race, and vet remain pending.

## P10-855 — Table.FromList row-scoped splitter scratch ownership

Default Table.FromList CSV splitting now charges parts/Value staging storage through a row-owned retainedByteReservation rather than accumulating it directly on EvaluationContext. The reservation includes a retained text-byte component and a temporary staging component. After the output RecordValue is built, only the temporary component is refunded; the split text charge is detached to the output table lifetime. A function-level cleanup guard releases the active row token on errors. Budget tests now cover rollback and a multi-row case proving prior-row scratch does not accumulate. Go execution and race/vet validation remain pending.

## P10-854 — CSV quoting peak scratch accounting

Fixed the default Table.ToList CSV combiner's peak scratch estimate. When a field requires quoting, strings.ReplaceAll first allocates the doubled-quote string and concatenation then allocates the surrounding-quote string. Both may coexist temporarily, so tableToListTextSizes now charges both with checked arithmetic. It charges the doubled-quote copy only when embedded quotes are present, avoiding a false charge when strings.ReplaceAll returns its input unchanged. Added an exact 128/129-byte peak-budget boundary regression, a no-op ReplaceAll allocation assertion, and test assertions that failed conversion rolls back its owned charges while success retains only the joined string and result-list slot. Production and regression-test commits are present. Go execution, race validation, gofmt, and vet remain pending; no passing test claim is made.

## P10-853 — Temporary scratch and lazy column capacity accounting

The default `Table.ToList` text-combiner path now separates its temporary row Value slice, `[]string` parts buffer, and CSV-quoted intermediate strings from the retained joined output string. Temporary charges use a row-scoped reservation released immediately after combining; only the joined string and result-list slot remain charged on success. Custom combiner arguments remain charged as potentially escaping callback inputs.

Lazy `Table.ToColumns` now grows its output column slices explicitly. It reserves the new capacity before allocation/copy, then refunds the previous capacity after all columns have moved. The retained charge therefore follows actual geometric slice capacity rather than logical row count. Added tests for scratch release on success/Close failure, CSV quoting estimates, and lazy capacity accounting. Local tests have not been executed.

## P10-852 — Scoped output-budget ownership for eager table conversions

`Table.ToRows`, `Table.ToColumns`, and `Table.ToList` now account for conversion-owned output storage through a dedicated retained-byte reservation. Failed conversions release only that reservation; successful conversions detach it so the returned value remains charged. Callback-produced values and temporary/source-side charges are not refunded. Added regression tests for both failure rollback and successful ownership transfer across all three APIs. Local tests have not been executed.

## P10-851 — Complete eager conversion cleanup contract

A follow-up audit found that `Table.ToColumns` had not received the result-clearing branch applied to `Table.ToRows` and `Table.ToList` in P10-850. Added the missing cleanup guard: when iterator Close fails (alone or joined with a read error), the named result is cleared. The shared regression test already exercises all three conversions and asserts invalid result values on close failure. Local Go tests have not been executed.

## P10-850 — Table conversion cleanup publication boundary

Fixed `Table.ToRows`, `Table.ToColumns`, and `Table.ToList` so a source iterator Close failure invalidates the conversion result: the functions now return an invalid Value together with the joined error rather than exposing a populated result alongside failure. Extended `TestTableEagerConversionsReturnCloseErrorAfterSuccessfulRead` to assert that no result is publishable after cleanup failure. Local Go tests have not been executed.

## P10-849 — Materialize close-failure rollback

Audited the public materialization failure path and added `TestMaterializeCloseFailureRollsBackSnapshotReservation` in `runtime/table_iterator_close_lifecycle_test.go`. It exercises a source iterator that reaches EOF but reports an error from Close; Materialize must surface that close error, discard the would-be snapshot, and release the complete schema/row-slot reservation. This locks down the deferred cleanup ordering in `materializeWithReservationAndStats`. Local Go tests have not been executed.

## P10-848 — Buffer public snapshot reservation handoff

Audited the public eager snapshot path: `Table.Buffer` delegates to `Table.Materialize`, so it inherits the explicit reservation Detach boundary introduced in P10-847. Added `TestTableBufferDetachesSnapshotReservationCharge` to lock down this public alias contract. The internal delayed Buffer path remains distinct and retains its exact reservation in shared delayed state. No table-level Dispose/Lease API was introduced; safely reclaiming snapshots shared by multiple readers still requires a separate ownership design. Local Go validation has not been executed; CI remains unverified where jobs fail with empty step lists.

## P10-847 — Materialize reservation detachment

Updated `runtime/table_iterator.go`: the public `Table.Materialize` API now calls `Detach` on the internal retained-byte reservation before returning the snapshot. This API returns no reservation token, so retaining a live, unreachable token would misrepresent ownership; the charge now explicitly remains with the enclosing evaluation result. Delayed Buffer continues to use `materializeWithReservation` directly and retains its live token in shared state. Added `TestMaterializeDetachesSnapshotReservationCharge` to verify the output charge remains accounted across multiple public Materialize calls. Validation remains pending.

## P10-846 — Delayed Buffer snapshot reservation ownership

Updated `runtime/stdlib_table_buffer.go`: delayed materialization now retains the exact `retainedByteReservation` returned with its published snapshot in shared delayed state. Added `runtime/stdlib_table_buffer_delayed_reservation_owner_test.go` to verify the shared token survives an individual reader Close and remains unchanged when another reader traverses the snapshot. This makes ownership explicit; it does not yet implement deterministic shared-snapshot disposal because Table has no table-level Close/dispose contract. Local Go validation has not been executed; CI remains unverified due to failed runs without usable job-step logs.

## P10-845 — Table.View over delayed Table.Buffer publication retry

Added `runtime/table_view_delayed_buffer_publication_retry_test.go`. The test composes Table.View.GetRows with a delayed Table.Buffer table, cancels the first consumer at the source EOF/publication boundary, then verifies retry on the same view iterator and traversal from an independent view iterator. It asserts that the delayed source is opened and closed exactly once. Test-only; no production/API/dependency change. Validation is pending and exact-HEAD focused, race, full-suite, and vet runs remain required.

## P10-844 — Repeated consumer cancellation after delayed snapshot publication

Added `runtime/stdlib_table_buffer_delayed_publication_retry_test.go` and `docs/P10-844.md`. The source cancels the first consumer context at EOF, after delayed materialization has published its snapshot. The same consumer then encounters a second, pre-canceled EvaluationContext before successfully resuming; an independent reader also traverses the published snapshot. Assertions cover complete ordered rows, consumer-local cancellation, and exactly-once source factory/Close. This is test-only; no production/API/dependency change. Validation has not been executed in this environment. Exact-HEAD focused, race, full-suite, and vet runs remain required.

## P10-832 — Concurrent Delayed Buffer retry handoff

Added `TestTableBufferDelayedConcurrentReaderTakesOverAfterTransientFailure`. Reader A enters the first source iterator while holding the shared delayed-materialization path; reader B begins an overlapping traversal. The first iterator then cancels A's host context after yielding a partial row. The test checks that A's attempt fails with a complete budget rollback and one iterator close, while B can open a fresh iterator, materialize and publish the complete snapshot. A third reader then reuses that snapshot without a source reopen or snapshot-byte charge.

The test covers the failure-to-retry handoff across independent consumers, successful publication ownership, and subsequent snapshot reuse. Validation is pending; the test has not been executed in this environment.
## P10-831 — Delayed Buffer transient retry lifecycle

Added `TestTableBufferDelayedTransientFailureCanRetryAndPublishSnapshot`. The first materialization attempt yields a row and then cancels its EvaluationContext. The test checks that the attempt returns cancellation, rolls its partial snapshot byte charge back to zero, and closes its source iterator once. A second traversal opens a fresh source iterator, completes materialization, and publishes the snapshot. A third traversal reuses the published snapshot without reopening the source or charging its retained snapshot bytes again.

This exercises the actual Delayed Buffer retry boundary across independent consumer iterators. It also verifies that a failed first attempt does not poison the shared delayed state and that successful publication is cached.

Validation is pending; the test has not been executed in this environment.
## P10-830 — Delayed Buffer partial-materialization rollback

Added `TestTableBufferDelayedFailedPartialMaterializationRollsBackSnapshotBytes`. Its source emits a row and then cancels the host context before materialization can finish. The test asserts that the failed delayed snapshot leaves zero retained snapshot bytes charged to the evaluation context and closes the source iterator exactly once.

This complements the lower-level `materializeWithReservation` rollback coverage with an end-to-end Delayed Buffer path. It verifies that a partially built snapshot is not published and its reservation is rolled back when cancellation interrupts the scan.

Validation is pending; the test has not been executed in this environment.
## P10-829 — Delayed Buffer snapshot byte-budget ownership

Added `TestTableBufferDelayedSnapshotBytesChargedOnlyToMaterializingContext`. It proves that the first consumer's EvaluationContext pays the retained snapshot materialization cost, while a later independent consumer reads the already-published snapshot without paying the same retained-storage byte charge again. The first context's byte balance remains stable after the second traversal, and the source factory is invoked once.

This documents the current ownership contract: the context that wins first materialization accounts for snapshot allocation; the shared delayed table reuses that snapshot. This does not yet add deterministic snapshot disposal or a general table-owned reservation lifecycle. Those require a broader API/lifetime design and remain open.

Validation is pending; the regression test has not been executed in this environment.
## P10-828 — Concurrent first readers of Delayed Table.Buffer

Added concurrent first-reader coverage for Delayed Table.Buffer. Twelve independent CountRows traversals race to trigger the first materialization; the test asserts that the shared factory opens the source exactly once, the single source iterator is closed once, and every reader observes the complete snapshot. This exercises the shared snapshot publication lock while preserving the documented single-consumer rule for each individual row iterator.

Validation is pending; the new concurrent test has not been executed in this environment. Run the focused test under the race detector and then the full suite.
## P10-827 — Delayed Table.Buffer terminal iterator cleanup

Fixed a lifecycle defect in `delayedBufferIterator`: a permanent error from the buffered snapshot iterator previously marked the wrapper closed without closing or releasing its inner iterator, and subsequent `Next` calls incorrectly appeared as normal EOF. The wrapper now closes and drops the inner iterator on terminal failure, preserves the original error, joins any close failure, and replays the terminal/close result on later calls. Added a regression test proving one-time cleanup, reference release, and stable error replay when both reading and closing fail.

Validation is pending. The regression test has been committed but has not been executed in this environment. CI runner allocation failures must not be interpreted as a passing test run.
## P10-826 — Join tail output ownership across EvaluationContexts

Extended the RightSemi/RightAnti ownership regression coverage to multiple emitted build-side rows and multiple EvaluationContexts. Each emitted row must detach exactly one output charge in the context that receives it; subsequent iterator calls may use a different context without moving or refunding previously detached output charges. The test also verifies that iterator Close releases iterator-owned build state while all emitted-row charges remain with their respective consumers. Test file: `runtime/table_join_right_semi_anti_multi_context_test.go`.

Validation remains pending: CI has historically failed before runner allocation (runner_id=0, no steps). The new test and preceding P10-825 tests have not been executed here. Run focused unit/race tests and the full suite on the exact HEAD before claiming success.

## P10-825 — RightSemi/RightAnti emitted-row ownership

Fixed a resource-ownership gap in `runtime/table_join_stream.go`: RightSemi and RightAnti previously returned a build-side row directly without detaching an output charge, even though iterator Close releases the materialized build snapshot reservation. Both paths now reserve an output-row charge, re-check cancellation, advance the tail cursor only on commit, and detach the charge to the caller. Added `runtime/table_join_right_semi_anti_output_ownership_test.go` covering byte-limit retry, cursor stability, and charge survival after Close. Details: `docs/P10-825.md`. Tests are committed but not yet executed; exact-HEAD focused, race, and full-suite validation remain required.

## P10-824 — Reservation Detach/Transfer linearization

Added `runtime/byte_reservation_detach_transfer_test.go` with 256 concurrent rounds for the `Detach` versus `Transfer` race. It asserts both valid serializations: Transfer-first moves the retained charge before Detach makes it caller-owned; Detach-first preserves the charge in the origin and rejects the later Transfer. In both cases the token relinquishes its ownership metadata and a later Release must not refund caller-owned bytes. Details: `docs/P10-824.md`. The test is committed but has not been executed in this environment; do not treat commit creation or workflow dispatch as a test pass. Exact-HEAD focused unit/race tests and full-suite validation remain required.

## P10-823 — Nested Table → Table → List reservation ownership

Added `runtime/table_nested_list_reservation_transfer_test.go` and `docs/P10-823.md`. The composed integration tests expand a nested Table and then a dynamic List while advancing the same cursor with three distinct EvaluationContexts. They assert ordered item production, generator call counts, per-caller output-charge ownership (72 bytes per emitted two-field row), zero charge in the EOF-only context, preservation of emitted-row charges after EOF/Close, and early Close without prefetching another list item. Test commits: `bdeb65ef75bf8d5b9a44fd4c5fc13b43e0c9d3f7` and `ed28df43ebdc69c3188618c0b88a68d236fff3b9`. The exact initial-test workflow (`47964518893`) failed all five jobs with empty `steps` arrays and runner ID 0; no Go test or race-detector command started. This is the recurring pre-runner Actions blocker, not evidence that the assertions passed or failed. Follow-up: cancellation and transient budget retry on the same composed chain, then audit failed-transfer rollback.

## P10-822 — Long-running cursor retention stress

Added `runtime/cursor_retention_stress_test.go`:
- 2,048 dynamic List cursor rounds covering explicit Close and EOF, checking list/context detachment and preservation of shared source memoization.
- 1,024 lazy Table cursor rounds each for explicit Close and EOF, checking wrapper reference release and exactly-once upstream Close.
- 512 ExpandListColumn early-close rounds, checking active nested ListIterator and upstream iterator cleanup.

Used deterministic structural assertions rather than flaky heap-size thresholds. Production review found the existing ListIterator, validating Table iterator, and ExpandListColumn ownership cleanup paths release their cursor-owned references; no production behavior change was warranted. Details: `docs/P10-822.md`.
- Exact test commit Actions run `47964239710` completed with all five jobs failed and `steps: null`; no Go compiler/test output was produced. Validation remains blocked before runner startup.

## P10-821 — Concurrent independent cursor stress

Added `runtime/table_cursor_concurrency_test.go`:
- 24 concurrent independent cursors over one lazy Table; validates factory overlap, independent full traversal, and per-cursor EOF.
- 16 concurrent ListIterators over one dynamic List; validates identical ordered results and exactly-once memoized production for each index.
- Closing a distinct idle ListIterator while another cursor is blocked in shared generation does not disrupt the active cursor.

The tests respect the documented single-consumer boundary: no concurrent Next on the same cursor and no Next/Close race. No production API or dependency change. Details: `docs/P10-821.md`.
- Exact test commit Actions run `47963988274` completed with all five jobs failed and zero steps recorded. No Go compiler/test output was produced; validation remains blocked before runner startup.

## P10-820 — Terminal reference release and independent cursor isolation

Released terminal-only metadata retained by the two expansion adapters:
- `expandListColumnIterator.Close` now clears the column-name string and schema column count after clearing pending row/item state, closing the active ListIterator, and closing the upstream table iterator.
- `expandTableColumnIterator.Close` now resets the outer schema column count and optional-column flag in addition to detaching both iterators and clearing pending rows, field/output slices, optional-field map, and column name.

Added structural cleanup tests for both adapters, including confirmation that ListIterator releases its list and construction context. Added interleaved independent-cursor tests for ExpandListColumn and ExpandTableColumn; closing one cursor must not affect the other cursor over the same immutable source. No public API/dependency/StandardLibraryVersion change. Details: `docs/P10-820.md`.
- Exact test commit Actions run `47963705178` completed with all five jobs failed and zero steps recorded. No Go compiler/test output was produced; validation remains blocked before runner startup.

## P10-819 — Nested iterator cleanup failures and ownership handoff

Added two cleanup-failure regressions:
- `TestExpandTableColumnJoinsNestedAndOuterCloseFailures`: explicit Close after a nested output row, with both nested and outer Close returning distinct errors. Verifies `errors.Is` preserves both, adapter ownership and pending values are cleared, and repeated Close does not rerun cleanup.
- `TestExpandTableColumnPreservesNestedCloseFailureWhenNestedReachesEOF`: nested EOF Close fails, outer cleanup also fails; initial Next, terminal Next, and subsequent Close retain both causes, with exactly-once cleanup.

The existing implementation correctly detaches nested ownership before Close, retains its error, closes outer, and joins both failures. No production change/API/dependency/StandardLibraryVersion change. Details: `docs/P10-819.md`.
- Exact test commit Actions run `47963419526` completed with all five jobs failed and zero steps recorded. No Go compiler/test output was produced; validation remains blocked before runner startup.

## P10-818 — Nested cursor early close, budget retry, and terminal failure

Added composed Table → nested Table → dynamic List lifecycle regressions:
- `TestNestedExpandTableThenListRetainsAcquiredItemAfterOutputBudgetFailure`: the generator's item is cached before output-field reservation fails; a fresh context must emit the same item without rerunning the producer.
- `TestNestedExpandTableThenListEarlyCloseReleasesActiveListCursor`: explicit early Close clears the active ListIterator/pending state and closes nested/outer table cursors exactly once without requesting another item.
- `TestNestedExpandTableThenListPermanentListFailureClosesBothOwners`: permanent list-production failure becomes stable terminal state, cascades cleanup once, and is not retried.

No production change was needed: the composed adapters already satisfy these lifecycle invariants. No public API/dependency/StandardLibraryVersion change. Details: `docs/P10-818.md`.
- Exact test commit Actions run `47963201830` completed with all five jobs failed and zero steps recorded. No Go compiler/test output was produced; validation remains blocked before runner startup.

## P10-817 — Nested cancellation recovery and skipped-row budget release

Fixed `expandListColumnIterator.Next` to release the per-row temporary working-set reservation after clearing an exhausted empty-list row, before scanning the next source row in the same call. This prevents skipped empty lists from accumulating temporary byte charges and falsely rejecting a later row that fits independently.

Added regressions:
- `TestExpandListColumnReleasesWorkingSetBetweenSkippedEmptyRows`: two empty lists followed by a non-empty row under a 150-byte per-row budget; verifies emission and zero temporary bytes after return.
- `TestNestedExpandTableThenListRetriesItemProducedDuringCancellation`: cancellation after a dynamic list generator publishes an item; fresh-context retry emits that memoized item and the next item, then closes both Table cursors once.
- `TestNestedExpandTableThenListRetainsOuterRowWhenOutputFieldCancels`: preserves the outer row across lazy output-field cancellation.

No public API/dependency/StandardLibraryVersion change. Details: `docs/P10-817.md`.
- Exact test commit Actions run `47962750493` completed with all five jobs failed and zero steps recorded. No Go compiler/test output was produced; validation remains blocked before runner startup.

## P10-816 — Nested Table/List expansion retry and ownership

Added `TestNestedExpandTableThenListPreservesCursorAcrossTransientListFailure`, an end-to-end Table → nested Table → dynamic List expansion regression. A transient first list production failure must preserve the nested/outer cursor chain; retry emits both items exactly once, generator calls match failure + two items + EOF, and nested/outer sources close exactly once. Existing adapter implementation satisfies the scenario; test-only, no API/dependency/StandardLibraryVersion change. Details: `docs/P10-816.md`.
- Exact test commit Actions run `47962189624` completed with all five jobs failed and zero steps recorded. No Go compiler/test output was produced; validation remains blocked before runner startup.

## P10-815 — Table.ToRecords factory and replay recovery

Added `TestTableToRecordsRetriesTransientFailureWhileReplayingCachedPrefix` and `TestTableToRecordsRetriesTransientIteratorFactoryFailure`. These pin transient recovery during lazy iterator creation and cached-prefix replay: committed output index remains stable, failed traversal is closed once, and retry emits the next row without skipping/recommitting. Test-only; no API/dependency/StandardLibraryVersion change. Details: `docs/P10-815.md`.
- Exact test commit Actions run `47961853433` completed with all five jobs failed and zero steps recorded. No Go compiler/test output was produced; validation remains blocked before runner startup.

## P10-814 — Table.ToRecords terminal ownership release

Updated `tableRecordsListState` to drop its retained Table reference on clean EOF, permanent failure, or cleanup failure, while retaining the repeatable Table across retryable transient failures. Added tests for EOF release, transient reopen/retry, terminal failure release, and read+close error aggregation. Internal-only; no API/dependency/StandardLibraryVersion change. Details: `docs/P10-814.md`.
- Exact test commit Actions run `47961499225` failed all five jobs with zero steps recorded. No Go compiler/test output was produced; validation remains blocked before runner startup.

## P10-813 — ExpandListColumn transient item retry retention

Added `TestExpandListColumnTransientItemFailureRetainsCursorForRetry`. It verifies that a transient generated-list item failure preserves the active ListIterator and pending source row, a fresh EvaluationContext retries successfully without replaying source acquisition, and explicit Close releases cursor/source exactly once. Test-only; no API/dependency/StandardLibraryVersion change. Details: `docs/P10-813.md`.
- Validation remains blocked: recent exact-HEAD Actions runs fail all five jobs before runner steps, with no Go compiler/test output. Do not treat this as a test pass or a Go test failure.

## P10-812 — ExpandListColumn permanent item-failure cleanup

Added `TestExpandListColumnPermanentItemFailureReleasesPendingCursorAndRow` to exercise the real terminal-error cleanup path. It checks active list cursor and pending-state release, upstream exactly-once Close, and stable terminal-error replay. Production cleanup is from P10-811. Details: `docs/P10-812.md`.
- Exact regression-test commit Actions run `47960973002` failed all five jobs with zero steps recorded. No Go compiler/test output was produced; test execution remains blocked before runner startup.

## P10-811 — ExpandListColumn active list cursor release

Fixed `expandListColumnIterator.clearPending` to close an active `ListIterator` before dropping it, releasing the retained source list and construction context on early termination. Added `TestExpandListColumnCloseReleasesActiveListCursor`. Details: `docs/P10-811.md`.
- Exact regression-test commit Actions run `47960602957` failed all five jobs with zero steps recorded. No Go compiler/test output was produced; validation remains blocked before runner steps.

## P10-810 — Nested expansion cleanup aggregation

Added a regression for nested-table EOF where both nested and outer iterator Close fail. It asserts both causes survive, each source closes once, and terminal Next/Close calls replay the cleanup result. Existing implementation already provides the required behavior; tests/docs only. Details: `docs/P10-810.md`.
- Exact regression-test commit Actions run `47960323607` failed all five jobs with zero steps recorded. No Go compile/test output was produced; validation remains blocked before runner steps.

## P10-809 — Combine input transition cleanup regression

Added a two-input streaming regression: when input 0 panics during EOF Close, Combine caches an input-indexed terminal error, closes input 0 once, and never opens input 1. Existing production state machine already enforces this; no production source change was needed. Details: `docs/P10-809.md`.
- Exact regression-test commit Actions run `47959994852` failed all five jobs with zero steps recorded. No Go compile/test output was produced; validation remains blocked before runner steps.

## P10-808 — View and Combine cleanup lifecycle regressions

Added regression coverage proving Table.View and Table.Combine convert upstream Close panics into stable terminal errors, release source references, replay terminal cleanup errors, and close each source once. Audited paths already use `invokeTableIteratorClose`, so this batch changes tests/docs only. Details: `docs/P10-808.md`.
- Exact P10-808 regression-test commit Actions run `47959697658` failed all five jobs with zero steps recorded. No Go compile/test output was produced; validation remains blocked by runner startup.

## P10-807 — Panic-safe nested iterator cleanup

ExpandTableColumn (nested and outer sources), ExpandListColumn, and Table.Column's lazy adapter now route upstream Close through `invokeTableIteratorClose`. Added panic regressions verifying cleanup continues across nested owners, errors are surfaced, and resources are closed at most once. No API/dependency/StandardLibraryVersion change. Details: `docs/P10-807.md`.
- Exact regression-test commit Actions run `47959342855` failed all five jobs with zero steps recorded. No Go compile/test output was produced; P10-807 remains unverified pending a green exact-HEAD run.

## P10-806 — Panic-safe cleanup across core table iterators

Production cleanup in fused Project/Filter/Distinct, Group (blocking and local streaming), Join, and Combine now uses the shared panic-safe `invokeTableIteratorClose` boundary. Added a six-wrapper panic regression matrix verifying error replay and exactly-once upstream cleanup. No API/dependency/StandardLibraryVersion change. Details: `docs/P10-806.md`.
- Exact test-commit Actions run `47958965598` failed all five jobs with zero steps recorded. No Go compiler/test output was produced; P10-806 remains unverified pending a green exact-HEAD run.

## P10-805 — Partial lazy iterator factory cleanup matrix

Added coverage for partial iterator + factory error, cleanup error aggregation, cleanup panic containment, and nil factory results. Confirms exactly-once cleanup and preservation of the initialization cause. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-805.md`.
- Exact code-commit Actions run `47958632253` failed all five jobs with zero steps recorded. This remains a pre-step runner/CI blocker; no Go test or compiler result is available. P10-805 assertions remain unverified until a green exact-HEAD run.

## P10-804 — Fused pipeline Close error replay

Extended the cross-wrapper lifecycle matrix to both fused Project → Filter → Distinct and Filter → Project → Distinct iterators. Explicit Close errors must replay through Next and repeated Close; upstream cleanup remains exactly once. Test-only. Details: `docs/P10-804.md`.
- Exact code-commit workflow `47958435958` failed all five jobs with zero steps recorded. This is consistent with the previously observed pre-step Actions runner failure; no Go test or compiler result is available. P10-804 remains unverified pending a green exact-HEAD run.

## P10-803 — Cross-wrapper explicit Close error replay

Expanded the explicit-Close lifecycle matrix across nine iterator wrappers. Each must replay an upstream Close failure through subsequent Next and repeated Close calls while closing the source exactly once. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-803.md`.
- Exact code-commit workflow `47958301036` failed all five jobs; every job completed with zero steps, so the failure occurred before test commands or diagnostics were exposed. The new assertions remain unverified. Do not infer a Go test failure or pass from this runner-level result.

## P10-802 — Align explicit Close regression with terminal error replay

Updated the fused Project/Filter/Distinct cleanup regression: after an explicit upstream Close failure, repeated Next calls must replay that failure rather than report clean EOF. Existing assertions still verify exactly-once cleanup and release of pending state. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-802.md`.
- Exact-HEAD Actions run `47958212548` failed in all five jobs within approximately two seconds; the job records contain no steps or actionable diagnostics. Treat this as an infrastructure/runner validation blocker, not evidence that the Go tests failed or passed. The P10-802 test change remains unverified until a green exact-HEAD run is available.

## P10-801 — Pre-start Close and cached close failures

- Fixed both fused Project/Filter/Distinct iterator variants to retain an upstream Close error as the terminal result; later Next calls now replay the close failure rather than silently returning EOF.
- Added composed Join → Filter → Project → Distinct regressions for Close before first Next (no lazy source open) and explicit Close failure replay across Next/repeated Close, with exactly-once source cleanup and budget refund. Production + tests; no API/dependency/StandardLibraryVersion change. Details: `docs/P10-801.md`.
- Exact-HEAD workflow `47957953811` completed with failure: Pinned Unicode table validation: failure; Lexer and parser fuzz campaigns: failure; Runner and artifact smoke test: failure; Unit tests: failure; Static analysis and race detector: failure. The job summaries do not expose actionable test/compiler diagnostics; root cause and test result remain unknown. Local execution remains unavailable because this environment cannot resolve github.com.

## P10-800 — Next after explicit Close

- Added a composed Join → Filter → Project → Distinct lifecycle regression: after one output row, explicit Close must refund retained budget, close the source once, and make subsequent Next calls return stable clean EOF without reading another source row or replaying the predicate. The existing fused iterator's closed-state guard already provides this behavior; test-only, no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-800.md`.
- Exact-HEAD workflow `47957698402` completed with failure: Pinned Unicode table validation: failure; Runner and artifact smoke test: failure; Static analysis and race detector: failure; Lexer and parser fuzz campaigns: failure; Unit tests: failure. Job-level logs have not yet yielded actionable diagnostics; root cause and test result remain unverified. Local execution remains unavailable because this environment cannot resolve github.com.

## P10-799 — Stable repeated EOF and Close lifecycle

- Added a one-row Join → Filter → Project → Distinct terminal-state regression. It checks repeated EOF, Close after EOF, repeated Close, and Next after Close following EOF without extra source advancement, predicate replay, or retained budget. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-799.md`.
- Exact-HEAD workflow `47957394512` completed with failure in all five jobs (runner smoke, Unicode validation, fuzz, unit tests, static/race). Downloading the Unit tests job log returned GitHub/Azure `BlobNotFound`; the root causes and Go test result remain unknown. Local execution is also unavailable because this environment cannot resolve github.com. Do not infer a test pass.

## P10-798 — Close after three EvaluationContext handoffs

- Added a single-row Join → Filter → Project → Distinct regression with two cancellation-driven handoffs and a successful third-context resume. Explicit Close before EOF must refund all three contexts, repeated Close must be idempotent, and the source must close once. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-798.md`.
- Exact-HEAD workflow `47957099715` completed with failure: Lexer and parser fuzz campaigns: failure; Pinned Unicode table validation: failure; Runner and artifact smoke test: failure; Unit tests: failure; Static analysis and race detector: failure. The workflow summary does not reveal root causes; local execution remains unavailable because this environment cannot resolve github.com. Do not infer that the regression passed.

## P10-797 — Close refunds retained budget after Distinct comparer failure

- Added Join → Filter → Project → Distinct coverage where the first row is committed and the next Distinct comparer returns a transient error. Explicit Close must refund retained iterator budget, repeated Close must be harmless, and the lazy source must close exactly once. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-797.md`.
- Exact-HEAD workflow `47956837922` completed with failure; jobs: Lexer and parser fuzz campaigns: failure; Runner and artifact smoke test: failure; Unit tests: failure; Pinned Unicode table validation: failure; Static analysis and race detector: failure. No conclusion about the regression's correctness can be drawn from the summary alone. Local execution remains unavailable because this environment cannot resolve github.com; prior job-log downloads returned BlobNotFound.

## P10-796 — Retry a transient Distinct comparer failure in a joined pipeline

- Added Join → Filter → Project → Distinct coverage with two identical projected rows. The first unique row is emitted; the comparer fails transiently on the duplicate and succeeds on retry.
- Verifies the first output remains committed, Filter/source work is not replayed, the pending duplicate is re-compared exactly once, duplicate suppression completes, and EOF/Close occur once. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-796.md`.
- Exact code-commit workflow `47956512262` completed with all five jobs marked failed (unit tests, fuzz campaigns, static/race, runner smoke, Unicode validation). The run exposes zero uploaded artifacts; job-log downloads in prior runs returned BlobNotFound. Local execution remains unavailable because this environment cannot resolve github.com. Failure causes and test assertions remain unverified; do not infer that the regression passed.

## P10-795 — Budget retry after a previously committed output row

- Added a two-row Join → Project → Filter regression: row one is emitted, then row two completes a nested dependency before its predicate exhausts the byte budget.
- Verifies the first output remains committed, the second source row is retained, its completed thunk is reused, only the pending predicate retries, and EOF/Close remain exact. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-795.md`.
- Exact code-commit workflow `47956113099` completed with all five jobs marked failed (unit tests, fuzz campaigns, static/race, runner smoke, Unicode validation). The Unit tests job log again returned BlobNotFound. A local `git clone` attempt also failed because this execution environment could not resolve github.com, so no local test result is available. Failure causes remain unverified; do not infer that the regression passed.

## P10-794 — Repeated row-level predicate dependency cancellation

- Added a two-row Join → Project → Filter regression. Each row's nested predicate dependency completes and cancels its active consumer context; a fresh context resumes the committed row and proceeds to the next cancellation boundary.
- Verifies each dependency/predicate executes once, source rows are not replayed or skipped, EOF is clean, and upstream Close occurs exactly once. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-794.md`.
- Exact code-commit workflow `47955697258` completed with all five jobs marked failed (unit tests, fuzz campaigns, static/race, runner smoke, Unicode validation). Job logs have not yet been retrieved, so causes and test assertions remain unverified; local execution is unavailable in this environment.

## P10-793 — Completed predicate dependency before budget failure

- Added a regression where Filter successfully forces and memoizes a nested Project dependency, then exhausts the active context budget before the predicate result is published.
- Verifies the outer predicate retries, the completed nested thunk does not rerun, and the Join source row is not reacquired.
- Verifies the emitted nested value, clean EOF, and exactly-once Close. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-793.md`.
- Exact code-commit workflow `47955312374` and its failed-job rerun both completed with all five jobs marked failed (unit tests, fuzz campaigns, static/race, runner smoke, Unicode validation). Job-log downloads returned BlobNotFound, so the failure causes and actual test assertions remain unverified. Treat this as a CI infrastructure/validation blocker until logs are accessible; do not infer that the new test passed.

## P10-792 — Join → Project → Filter predicate dependency byte-budget recovery

- Added a transient byte-budget regression for a nested lazy predicate dependency after Join → Project.
- Verifies the thunk remains retryable, the Join input row is retained, and a fresh EvaluationContext completes the predicate without reacquiring the source row.
- Verifies the successful nested thunk is memoized for later output reads, followed by clean EOF and exactly-once Close. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-792.md`.
- Exact-HEAD push workflow run `47955016571` started; at inspection, Unit tests and fuzz campaigns were queued while runner-smoke, Unicode validation, and static-analysis/race jobs had failed. GitHub log downloads returned BlobNotFound, so the causes and Go test result remain unverified.

## P10-791 — Join → Project → Filter predicate cancellation recovery

- Added a cancellation/retry regression for a nested lazy predicate dependency after Join → Project.
- The nested thunk cancels the first consumer context while returning a value. The test asserts the source row, completed thunk result, and committed predicate are retained; a healthy retry returns the row without repeating the predicate, thunk, or source acquisition.
- Verifies clean EOF and exactly-once upstream Close. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-791.md`.
- Local execution remains unverified; exact-HEAD CI is required.

## P10-932 — Join build graph detachment

After successful right-side materialization, streaming Join drops the original build-source pointer and the private snapshot's provenance edge to that source graph. Retry behavior is unchanged because detachment occurs only after materialization succeeds. Right Semi, Right Outer, and Full Outer now join Right Anti in the right-tail row-release regression coverage. A dedicated test checks source-graph detachment and budget cleanup. Details: `docs/P10-932.md`.
- Validation: local Go tests, gofmt, race, and vet not run. GitHub Actions run #17081 was retried; all five jobs again failed before runner allocation (empty step lists/no logs), so no source test result is available.


## P10-1210 — Join optimizer predicate-order invariance

- Added `runtime/table_join_order_predicate_permutation_test.go`: cyclically reorders the dense nine-relation predicate set and checks the optimized relation order and cost estimates remain invariant.
- The test intentionally excludes `StatisticsEvidence.PredicateIndex` from cross-input comparisons because it is defined against the caller's predicate slice.
- Test-only change; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-1210.md`.
- Validation: Go commands were not run in this environment. The exact-HEAD Actions run must be inspected; recent runs have failed before useful test logs, so this change is not reported as passing.


## P10-1211 — Join optimizer relation-index permutation invariance

- Added `runtime/table_join_order_relation_permutation_test.go`: permutes the eight-relation dense graph, remaps predicate endpoints, and verifies the logical plan and estimates remain invariant after mapping indexes back.
- Compares logical order, row/NDV/skew estimates, work, and heuristic marker across four deterministic permutations. Complements P10-1210 predicate-order coverage.
- The permutation regression exposed caller-index tie breaks. Production planning now uses relation-name ranks for DP replacement, bounded-frontier ranking, and final-plan selection; predicate ranking identities also use relation names. No public API/dependency/StandardLibraryVersion change. Details: `docs/P10-1211.md`.
- Validation: Go commands were not run in this environment. Exact-HEAD CI remains required; recent runner failures had no executed steps and are not test evidence.


## P10-1212 — Stable-rank Top-K frontier verification

- Added `runtime/table_join_order_frontier_stable_rank_test.go`: validates stable-rank Top-K retention against a complete sorted reference for 96 equal-cost candidates, plus cross-namespace logical-sequence comparison.
- Test-only change; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-1212.md`.
- Validation: tests have not been executed in this environment; focused Go test, full suite, race, vet, and exact-HEAD CI remain required.


## P10-1213 — Cardinality-aware frontier reservation

- Production optimizer now uses a retention wrapper that keeps one minimum-row continuation alongside ordinary work-ranked Top-K candidates. This addresses the fact that accumulated work is sunk cost and alone does not predict future transition cost.
- When feedback is active, the minimum-row candidate is selected across all lineages while the existing cheapest non-feedback baseline is protected from replacement.
- Added `runtime/table_join_order_frontier_cardinality_reserve_test.go` covering a case where the retained low-row prefix has a cheaper next-stage continuation, and a case preserving both feedback cardinality path and baseline.
- Details: `docs/P10-1213.md`. Tests and gofmt have not been executed in this environment.


## P10-1214 — Conservative Pareto pruning

- Added `joinOrderDPStateDominates` and `pruneJoinOrderDominatedStates` in `runtime/table_join_plan.go`; invoked before bounded Top-K retention once a subset exceeds the frontier threshold.
- Dominance is intentionally conservative: no worse work/rows, no smaller per-key NDV, no larger maximum frequency, identical exact distributions, same feedback lineage, and no heuristic-to-exact elimination; exact accuracy itself counts as a strict improvement when all other modeled dimensions are equal. The production Pareto pass is disabled when execution feedback is configured because feedback fingerprints depend on ordered prefixes.
- Added `runtime/table_join_order_pareto_frontier_test.go` for dominated states, incomparable trade-offs, evidence lineage, and exact-vs-heuristic preservation. Details: `docs/P10-1214.md`.
- Validation not executed in this environment; gofmt, focused/full Go tests, race, vet, and exact-HEAD CI remain pending.


## P10-1215 — Exhaustive Join-order oracle

- Added `runtime/table_join_order_oracle_test.go`: an independent test-only enumerator explores every connected left-deep order for a restricted model (single-column equality edges, no residual filters, no feedback, no frequency maps), carrying per-key NDV and cumulative work.
- Added a nine-relation star fixture; it requires exactly 80,640 complete orders and checks that bounded DP matches the exhaustive minimum work and stable logical order.
- The oracle reuses the runtime cardinality estimator but not DP state signatures, frontier retention, Top-K, or Pareto pruning. It is an exact-search oracle for the stated estimator model, not a real-execution-cost oracle. Details: `docs/P10-1215.md`.
- Validation not yet executed; gofmt, focused/full tests, race, vet, and exact-HEAD CI remain pending.


## P10-1216 — Multi-predicate exhaustive Join oracle

- Expanded `runtime/table_join_order_oracle_test.go` to enumerate transitions with multiple predicates connecting a candidate relation to the current prefix.
- Oracle independently implements deterministic predicate ranking, extra equality selectivity, rational residual selectivity, and per-key NDV propagation; only the cardinality-estimation primitive is shared with production.
- Added cyclic multi-predicate and composite-key/residual-selectivity fixtures. The nine-relation star still asserts exactly 80,640 complete orders.
- Execution feedback and exact value-frequency maps remain outside the oracle's declared model. Details: `docs/P10-1216.md`.
- Validation remains pending; formatting, focused/full tests, race, vet, and exact-HEAD CI must be confirmed.


## P10-1217 — Join-order oracle quality metrics

- Extended `runtime/table_join_order_oracle_test.go` to report exhaustive complete-order count, visited prefix count, legal transition count, bounded-plan estimated work, absolute gap, and relative gap in basis points.
- Relative-gap arithmetic uses `math/big` to avoid overflow in the intermediate multiplication. Existing oracle fixtures still require exact estimated-work agreement; these metrics establish the reporting baseline for future adversarial Frontier-loss tests.
- Counts are test diagnostics, not production DP-state counters: exhaustive prefixes are deliberately not merged. Details: `docs/P10-1217.md`.
- Validation remains pending; formatting, focused/full tests, race, vet, and exact-HEAD CI must be confirmed.


## P10-1218 — High-NDV continuation reservation

- Confirmed the no-feedback frontier budget is 128; the 32-state condition only triggers maintenance. Added a 129-state Pareto-incomparable regression where work-only Top-K discards a high-NDV path that produces a cheaper subsequent equality join.
- Extended frontier retention to reserve both the smallest-row state and the highest per-key NDV state, in addition to the existing feedback-baseline protection. Newly reserved states are marked heuristic.
- This isolates a frontier-policy counterexample; it is not yet an end-to-end optimizer graph proving a globally suboptimal returned plan. Details: docs/P10-1218.md.
- Validation remains pending: gofmt, focused/full tests, race, vet, and exact-HEAD CI.


## P10-1219 — Independent continuation reservations

- Code review found that P10-1218's low-row reservation returned early when its candidate was already in Top-K, preventing the high-NDV reserve from running. Refactored the helper so low-row and high-NDV reservations are independent while both protect the existing feedback baseline.
- Strengthened the 129-state regression to assert that the minimum-row candidate is already retained by work-only Top-K while the high-NDV candidate is not. This specifically covers the previously missed early-return branch.
- This fixes reserve composition but is not yet an end-to-end optimizer graph proof. Details: docs/P10-1219.md.
- Validation remains pending: gofmt, focused/full Go tests, race, vet, and exact-HEAD CI.


## P10-1330 — Empty and singleton Pareto grouping invariants

- Added `runtime/table_join_order_pareto_group_boundary_test.go` to cover empty and singleton inputs for the shared measured/unmeasured compatibility-group builder.
- Verifies initialized empty lookup state, zero diagnostics for empty input, exact singleton membership, measured fingerprint-entry/bucket accounting, and zero sort comparisons for a singleton.
- Test-only change; no production/API/dependency/StandardLibraryVersion change and no performance claim. Details: `docs/P10-1330.md`.
- Validation was not executed in this environment. The preceding exact-HEAD workflow for `e63606bb9460e3012d042697e73cb9792777775d` completed with failure before a useful Go test result; do not infer that the new test passed or failed.


## P10-1331 — Trivial Pareto group sort fast path

- Production change: skip sorting the compatibility-group order when it contains zero or one group; those sequences are already ordered. Multi-group ordering and its comparator remain unchanged.
- Existing P10-1330 measured boundary regression asserts zero sort-comparison diagnostics for empty/singleton input; no new benchmark or measured speedup is claimed.
- Details: `docs/P10-1331.md`.
- Local validation was not executed. P10-1330 exact-HEAD GitHub Actions reported all five jobs failed; workflow logs were unavailable (404), so root cause remains unresolved and must be investigated before treating CI as a code regression or as infrastructure-only.


## P10-1332 — Join DP statistics copy-on-write ownership

- Added regression coverage for unchanged shared reads, first-write branch copying, sibling isolation, and present-zero versus absent-key semantics in `runtime/table_join_stats_cow_test.go`.
- Added allocation-reporting benchmarks for unchanged and changed copy-on-write paths; benchmark results are pending and no performance claim is made.
- Confirmed the intended ownership contract: nil branch overlays read immutable parent maps; non-nil overlays are branch-owned. Nested exact-frequency buckets remain shared immutable data and are not mutated by this change.
- Details: `docs/P10-1332.md`.
- Local tests, race detector, vet, and benchmarks were not executed in this environment. CI root-cause investigation remains open.


## P10-1333 — Exact value-frequency ownership boundary

- Audited the three Join DP statistics structures and documented their distinct ownership models: branch-local COW overlays for `distinct`/`maxFrequency`; clone-once/share-twice immutable nested buckets for exact `valueFrequency`; cloned initial relation distributions.
- Extracted `joinOrderValueFrequencyForJoinedKeys` from the DP transition and added tests for shared bucket identity, source-map isolation, and empty distribution handling.
- Exact histogram propagation remains restricted to one connecting predicate with no residual selectivity factors; unrelated distributions are not carried forward.
- Details: `docs/P10-1333.md`.
- Local tests, race, vet, and benchmarks were not executed. The latest five-job workflow failed, but GitHub job-log download returned 404 BlobNotFound; no test output was available and the cause remains unresolved.


## P10-1334 — Multi-branch exact histogram isolation

- Added sibling-result isolation coverage for the exact value-frequency map constructor.
- Added a four-relation cyclic Join regression that explores alternative DP orders, checks deterministic repeated planning, and verifies the optimizer does not mutate caller-owned exact histograms.
- Reviewed the CI workflow and latest five-job run. Every job, including runner/artifact smoke, is marked failed; log retrieval returns 404 BlobNotFound. The failure cause remains undetermined, and no unsupported workflow edits were made.
- Local Go tests, race detector, and vet were not executed in this session.
- Details: `docs/P10-1334.md`.


## P10-1335 — Exact residual Join histogram validation

- Added table-driven validation coverage for exact post-residual value distributions: valid partial/empty results, unknown values, zero buckets, counts exceeding raw buckets, nil input, and aggregate overflow.
- Added an optimizer integration regression proving a valid exact residual distribution determines the resulting Join cardinality without mutating caller-owned input.
- The residual distribution remains usable only for a single connecting predicate; multi-predicate and additional-selectivity paths do not propagate it as an exact output histogram.
- Local Go tests, race detector, and vet were not executed. CI runs continue to fail across independent jobs including runner smoke; downloadable logs remain unavailable, so the cause is unresolved.
- Details: `docs/P10-1335.md`.


## P10-1336 — Residual selectivity with multiple Join predicates

- Fixed a cardinality gap: a valid exact residual frequency map on the first connecting predicate was previously omitted when the same transition had additional connecting predicates.
- The optimizer now validates that distribution and applies its exact filtered/raw row ratio as a selectivity factor to the combined multi-predicate estimate.
- Single-predicate joins still retain the filtered exact histogram; multi-predicate joins do not propagate that predicate-specific histogram as if it described the complete output.
- Added a regression with 62 first-predicate equality matches, a 6/62 residual reduction, and a 1/2 second-predicate selectivity; expected estimate is 3 rows and remains heuristic due to predicate correlation.
- Local Go tests, race detector, and vet were not executed in this session.
- Details: `docs/P10-1336.md`.


## P10-1337 — Compose exact residual buckets with selectivity factors

- Fixed a single-predicate cardinality edge case: the exact residual-distribution row override previously discarded additional residual selectivity factors.
- The exact-row override now applies only when no additional factors remain; otherwise those factors are applied to the exact filtered bucket count.
- Exact output histogram propagation remains disabled when additional selectivity factors are present.
- Added a regression where equality produces 62 rows, the exact residual distribution retains 6, and an independent 1/2 selectivity yields 3 rows.
- Local Go tests, race detector, and vet were not executed in this session.
- Details: `docs/P10-1337.md`.


## P10-1338 — Join estimate statistics invariants

- Added a three-relation, multi-predicate regression that checks all public per-step statistics arrays align with join-step count.
- The test enforces estimated join-key NDV <= estimated output rows and finite, non-negative skew ratios.
- No production change was made because this audit did not establish another correctness defect; this increment strengthens observable invariants.
- Local Go tests, race detector, and vet were not executed in this session.
- Details: `docs/P10-1338.md`.




## P10-1343 — Classify Join statistics evidence in the Cost Model

Added explicit unknown/heuristic/partial/complete/inconsistent Join statistics quality. Impossible counter combinations now fall back to the deterministic cardinality prior rather than being silently trusted. When evidence is partial or inconsistent, physical strategy comparison can use the bounded worst-case hot-bucket candidate cost, exposed separately from expected TotalCost. Added classification, conflict fallback, and strategy-selection regressions. Local Go tests, race detector, and vet were not run; CI still fails without step details. Details: docs/P10-1343.md.

## P10-1342 — Separate maximum-bucket evidence from NDV evidence

Join cost estimation no longer treats a maximum-bucket observation as proof that all remaining hashable rows have unique keys. When NDV and duplicate-row counters are absent, it retains the deterministic square-root prior and marks cardinality heuristic, while still using the measured maximum bucket for skew risk. Maximum bucket counts are clamped to hashable build rows so stale or inconsistent telemetry cannot inflate skew and worst-case cost beyond the indexed population. Added regressions for max-bucket-only telemetry and out-of-range counters. Validation remains pending; no local Go test, race, vet, or benchmark pass is claimed. Details: docs/P10-1342.md.

## P10-1341 — Expose confidence for Join skew estimates

- Added a per-step exactness signal alongside estimated Join skew ratios.
- The signal is true only when a complete exact frequency distribution determines the joined key buckets, with no rational selectivity factors or feedback blending.
- NDV-only estimates, partial statistics, multi-predicate combinations, and feedback-adjusted cardinalities remain explicitly heuristic; a numeric zero no longer looks like proof of no skew.
- Extended immutable DP history materialization and added exact/incomplete statistics regressions.
- Local Go tests, race detector, and vet were not executed in this session.
- Details: docs/P10-1341.md.

## P10-1340 — Use the fractional average in Join skew ratios

- Corrected skew ratio calculation to use the mathematical average bucket size (rows / NDV) rather than rounding that average up with integer ceiling division.
- The previous rounding hid skew when row count was not divisible by NDV; e.g. 10 rows, NDV 6, and max bucket 2 was reported as 1.0 instead of 1.2.
- Uses bounded float conversion before multiplication to avoid uint64 overflow in NDV * maxFrequency.
- Added non-divisible-average, monotonicity, and uint64-boundary regression tests.
- Local Go tests, race detector, and vet were not executed in this session.
- Details: docs/P10-1340.md.

## P10-1339 — Calculate skew per Join key

- Fixed multi-predicate skew diagnostics: maximum frequency and average bucket size are now compared within the same predicate key instead of mixing the largest frequency from one key with the smallest NDV from another.
- The reported step skew is the maximum of the independently computed per-key ratios.
- Added tests for heterogeneous key NDVs/frequencies, empty inputs, and row-count bounds.
- Local Go tests, race detector, and vet were not executed in this session.
- Details: `docs/P10-1339.md`.


## P10-1346 — Join DP statistics-confidence lineage

- Implemented per-step heuristic-confidence tracking in immutable DP history and exposed it on `JoinOrderPlan`.
- Included confidence lineage in state signatures and made Pareto dominance require matching lineage, preventing cross-confidence pruning.
- Added focused regression tests for state identity, dominance, and history materialization.
- Local Go tests, race detector, vet, and benchmarks were not executed; validation remains pending.
- Details: `docs/P10-1346.md`.


## P10-1347 — Confidence-aware Join DP frontier retention

- Added a dedicated strongest-statistics-confidence reservation to bounded Join DP frontier retention. The reservation is composed with existing baseline, minimum-cardinality, NDV, and skew signals rather than replacing them.
- Confidence ranking minimizes the number of heuristic transitions; ties use the existing stable candidate ranking.
- Added regression coverage for exact-path retention, tight-capacity conflicts, and input permutation invariance.
- Validation remains pending. Recent GitHub Actions jobs were created without runner assignment (runner_id=0, empty steps), so their failures do not establish a Go test failure or a passing result.


## P10-1348 — Confidence-aware adaptive frontier budget

- Added a bounded second-stage budget adjustment: when the best-confidence candidate lies just beyond the work-ranked cutoff and the cost gap is small relative to the overall work spread, the frontier receives additional capacity for neighboring alternatives.
- The adjustment composes with boundary-gap adaptation and the P10-1347 strongest-confidence reservation. It is deterministic under candidate permutation and capped by candidate count and a 2x budget ceiling.
- Added tests for near-boundary expansion, remote-candidate non-expansion, permutation invariance, invalid budgets, and capacity bounds.
- During review, updated older Join DP history tests to pass and assert the new per-step confidence field.
- Go formatting, focused/full tests, race, vet, and benchmarks remain unverified because GitHub Actions runners have not started (runner_id=0, steps=0). Details: docs/P10-1348.md.


## P10-1349 — Join plan confidence/regret measurement

- Added a deterministic capacity matrix that compares bounded Join DP work with the independent exhaustive connected-order oracle.
- The test reports per-step heuristic cardinality transitions and confidence coverage alongside scalar work regret, avoiding the mistake of treating evidence quality as a cost metric.
- Repeated runs at each capacity must reproduce both the selected relation order and confidence lineage.
- Added paired complete-exact-frequency and missing-frequency fixtures to verify that per-step confidence flags track the evidence actually supplied.
- Partial-coverage/mixed-edge evidence and executable CI validation remain follow-up work; local Go tests were not run in this session. Details: docs/P10-1349.md.


## P10-1350 — Partial statistics confidence propagation

- Added a four-relation chain with complete frequency distributions on two edges and a deliberately incomplete distribution on the middle edge.
- The regression requires the chosen plan to contain both exact and heuristic steps and to mark the overall plan heuristic, ensuring partial frequency coverage is not silently promoted to exact evidence.
- This extends P10-1349's paired all-exact/all-missing fixtures to mixed evidence within one plan. Local tests remain unexecuted; CI runner assignment is still unavailable. Design and next steps: `docs/P10-1350.md`.


## P10-1351 — Multi-class cardinality evidence lineage

- Added the public JoinCardinalityEvidence classification and JoinOrderPlan.CardinalityEvidenceAfterStep while retaining EstimatedCardinalityIsHeuristicAfterStep for compatibility.
- DP history now stores and replays evidence classes in execution order. DP state identity and Pareto dominance both include a packed three-bit-per-step evidence lineage so states with different evidence provenance cannot silently collapse.
- Classification distinguishes exact, estimated, unavailable frequency/residual evidence, feedback-adjusted, compound, and compound-with-feedback transitions.
- Added unit coverage for classification, immutable-history materialization, legacy history defaults, and evidence-sensitive state identity/dominance. The mixed partial-frequency regression now checks public evidence classes.
- Added end-to-end public-plan assertions for feedback-adjusted and compound evidence classes. Executable Go validation remains outstanding. GitHub Actions continues to fail before runner assignment; no tests are claimed as passing.


## P10-1352 — Quantified statistics evidence coverage

- Added CoverageBasisPoints to key-statistics classification and left/right basis-point coverage to public predicate statistics evidence. This is deliberately separate from confidence: a complete distribution that conflicts with aggregate metadata can have 100% row coverage while remaining Estimated.
- Added EvidenceCoverageBasisPointsAfterStep to public plans. Each step reports the conservative minimum coverage across both sides of every equality predicate used. Intermediate joined inputs count as fully covered only when their exact value-frequency distribution was propagated; stale base-table coverage is not reused.
- Stored coverage in immutable DP history and a two-byte-per-step lineage. State signatures and all three Pareto dominance implementations preserve the distinction between different coverage paths.
- Added overflow-safe ratio tests, public partial-coverage tests, history ordering/state identity tests, and a chained exact-distribution propagation test.
- Go execution validation remains outstanding because GitHub Actions jobs continue to fail before runner assignment; no passing test result is claimed.


## P10-1353 — Execution feedback calibration error diagnostics

- Added MedianRelativeErrorPercent to JoinExecutionCalibrationAssessment. It reports abs(observed median - optimizer estimate) / max(estimate, 1), rounded up, independently for each Join stage.
- Added MaxMedianRelativeErrorPercent to JoinExecutionCalibrationPolicy. A zero value disables the optional guardrail. Large prediction error is not treated as low-quality feedback by default: repeated execution observations may be stable and reveal a weak original estimate.
- Relative-error calculations use math/big to avoid uint64 overflow and saturate the reported percentage when it cannot fit uint64.
- Added tests for under/over-estimation, opt-in guardrail rejection, and uint64 boundary behavior.
- Go execution validation remains outstanding; no passing test result is claimed.


## P10-1354 — Join feedback provenance propagation

- Added `TimestampedSampleCount` to `JoinExecutionCalibration`. Partial timestamp coverage is now measurable without misrepresenting a partial set of timestamps as a complete observation window; the existing complete-window bounds retain their prior semantics.
- Added `JoinExecutionCalibrationProvenance` to calibration assessments, carrying the exact plan ID, sample count, detached execution ID list, timestamped sample count, and complete window bounds.
- Assessments now retain the exact `JoinExecutionCalibrationPolicy` snapshot that produced the decision.
- `JoinOrderStageFeedback` now carries source plan ID, timestamp coverage and bounds, per-stage relative spread and median estimate error, policy snapshot, and calibration decision reason.
- Added tests for partial timestamp coverage, provenance detachment, and propagation of calibration diagnostics into stage feedback.
- Go execution validation remains outstanding; no passing test result is claimed.


## P10-1355 — Explainable Join feedback quality summary

- Added AssessJoinOrderStageFeedbackQuality and its explicit policy/result types.
- Freshness is classified as fresh, stale, unknown, or future. Partial timestamp coverage reports exact basis points but remains freshness-unknown; a partial time range is never treated as a complete freshness window.
- Sample sufficiency, timestamp coverage, dispersion, estimate error, and provenance completeness remain independent fields. Estimate error is diagnostic-only unless the caller configures a maximum threshold.
- EligibleByPolicy is an explicit conjunction of documented gates, not a weighted quality score. The function does not mutate feedback or change existing optimizer acceptance behavior.
- Added tests for independent dimensions, partial timestamps, freshness states, policy thresholds, and malformed input.
- Go execution validation remains outstanding; no passing test result is claimed.


## P10-1356 — Deterministic batch Join feedback quality assessment

- Added a batch assessment API that reuses P10-1355 per-stage evaluation and returns entries in stable fingerprint order.
- Added stable rejection reasons for stale, unknown/future timestamps, insufficient samples, excessive dispersion, configured estimate error, and incomplete provenance.
- Added aggregate total/eligible/rejected counts and per-reason accounting without a weighted score.
- Duplicate stage fingerprints and malformed entries fail explicitly; input feedback is not mutated.
- Added tests for sorting, aggregation, multiple independent rejection reasons, duplicate/malformed entries, and empty batches.
- Go formatting, focused/full tests, race, vet, and benchmarks remain unexecuted; no passing test result is claimed.


## P10-1357 — Explainable planner diagnostics for Join stage feedback

- Added DiagnoseJoinOrderStageFeedbackForPlan to compare each evidence fingerprint with the exact prefixes of a supplied plan.
- Reports applied, decayed, zero-weight, expired, unknown-time, future-time, and unmatched outcomes with original/effective weights, age, and matched stage ordinal.
- Added deterministic ordering and mutually exclusive summary counters. The projection mirrors the existing linear freshness decay but does not execute DP or claim historical application.
- Added tests for matching, unmatched feedback, deterministic decay, applied/zero-weight boundaries, immutability, invalid policies, duplicates, and malformed weights.
- Added a guard for plans with fewer than two relations.
- Go formatting, focused/full tests, race, vet, and benchmarks remain unexecuted; no passing test result is claimed.


## P10-1358 — Join optimizer explain projection

- Added a typed, schema-versioned explain report combining the detached table plan, Join plan fingerprint, relation order, estimated work, heuristic/fallback metadata, and per-stage optimizer evidence.
- Each stage projects estimated rows, cardinality evidence, evidence coverage, and an optional feedback diagnostic attached only by exact stage fingerprint.
- Added deterministic JSON serialization and detached plan cloning; this is a projection of an already selected plan and does not change optimizer decisions.
- Added tests for stage mapping, decayed feedback, metadata projection, input immutability, deterministic JSON, and invalid plans.
- Go formatting, focused/full tests, race, vet, and benchmarks remain unexecuted; no passing result is claimed.


## P10-1359 — Pareto frontier decision diagnostics

- Instrumented the actual DP path to count candidates removed by Pareto dominance pruning separately from capacity-limited Top-K truncation.
- Added `OptimizeInnerJoinOrderWithFrontierExplain`, returning the exact selected plan plus versioned per-subset retention decisions and aggregate counters.
- Decisions include subset relation indexes, candidate count, preceding Pareto removals, baseline/final budgets, capacity-truncated count, work spread, and boundary gaps.
- Added plan-equivalence, feedback-mode, event-accounting, and invalid-input tests.
- Candidate-level identities/reasons are intentionally not claimed yet: the current production Top-K path discards candidate identities. Go test execution remains unverified due CI runner allocation failures.


## P10-1360 — Bounded candidate-level Frontier explanations

- Added individual candidate decisions at the actual DP dominance-pruning and Top-K retention boundaries.
- Pareto decisions include the removed candidate signature and a deterministic pre-prune dominance witness.
- Capacity decisions distinguish stable rank cutoff from displacement by protected continuation reservations.
- Candidate records expose relation order, estimated rows/work, and reason; records are sorted deterministically.
- Enforced a hard 256-record per-run cap and expose the omitted count.
- Added tests for repeat-run determinism, reason/witness integrity, cap enforcement, and existing optimizer-plan equivalence.
- Go test execution remains unverified because GitHub Actions runner allocation has not completed; no test pass is claimed.


## P10-1361 — Unified Join optimizer Explain (schema v2)

- Added `BuildJoinOrderExplainReportWithFrontier` and `ExplainJoinOrderWithFrontierJSON`.
- One report now combines the actual selected Join plan, plan fingerprints, per-stage cardinality/evidence, feedback diagnostics and summary, per-subset frontier decisions, and bounded candidate rejection records.
- The legacy schema-v1 Explain API remains unchanged; unified API emits schema version 2.
- Nested frontier slices are detached from the source diagnostic report.
- Added integration, deterministic JSON, round-trip, and invalid-feedback tests.
- Full Go execution validation is pending GitHub Actions runner allocation.


## P10-1362 — Selected Join DP lineage

- Added compact immutable parent links to DP states when diagnostics are enabled.
- Captures each selected transition's added relation, connecting predicate indexes, prefix relation order, estimated rows, and cumulative work.
- Exposes the final selected path through `JoinOrderFrontierExplainReport.SelectedLineage`, included in unified schema-v2 Explain.
- Normal optimizer runs with diagnostics disabled do not allocate lineage nodes.
- Added integration assertions for order consistency and predicate connectivity.
- Go test execution remains unverified because Actions jobs have no allocated runner.


## P10-1363 — Candidate rejection source lineage

- Candidate rejection records now identify the parent DP state and relation-order prefix that generated the candidate.
- Records include added relation, connecting predicate indexes, and parent rows/work estimates.
- Capacity rejections include deterministic rank and retention budget; Pareto rejections preserve their actual dominance witness.
- Existing 256-record hard limit remains; metadata is materialized only for recorded decisions.
- Unified Explain deep-copies new nested slices.
- Tests assert predicate connectivity, parent-prefix identity, and rank/budget semantics.
- Go test execution remains unverified pending a functioning Actions runner.


## P10-1364 — Bounded rejected-candidate ancestry

- Added ordered ancestry snapshots for rejected candidates, capped at eight parent states per record.
- Pareto decisions additionally include the actual dominator's bounded ancestry and omitted-depth count.
- Ancestry is materialized only when a candidate decision slot remains; the 256-decision limit is unchanged.
- Avoided repeated growing relation-order prefixes in ancestry nodes; parent order plus ordered steps preserve context.
- Unified Explain deep-copies nested ancestry predicate slices.
- Tests cover ancestry ordering, signatures, estimates, dominator linkage, and depth truncation.
- Actions job steps were empty and log downloads returned BlobNotFound; Go execution validation remains unverified.


## P10-1365 — Join Frontier decision graph

- Added deterministic graph projection for selected DP lineage, rejected-candidate ancestry, Pareto dominator ancestry, and Top-K generation paths.
- DP state nodes are deduplicated by stable signature; directed edges identify selected path, candidate ancestry, dominator ancestry, candidate parent, and Pareto dominance.
- Unified Explain schema v2 exposes `decisionGraph`; legacy schema-v1 APIs remain unchanged.
- Added 4,096-node and 8,192-edge hard limits, unique omitted-node/edge counters, omitted ancestry-depth accounting, and deterministic sorting.
- Tests cover graph connectivity, deterministic output, and node-budget enforcement.
- Latest Actions jobs continue to expose empty step lists; Go execution validation remains unverified.

## P10-1437 — CSR predicate collection ordering

- Added an explicit ordering contract test for CSR-backed connecting-predicate collection.
- Verified raw output order across multiple prefix permutations and mixed predicate endpoint orientations: prefix order first, original input order within each pair bucket.
- The test deliberately avoids sorting results, so it detects accidental ordering changes that the existing set-equivalence test would hide.
- Test execution remains outstanding; no passing result is claimed.

## P10-1438 — Deterministic CSR differential coverage

- Added reproducible graph cases for relation counts 2–12, 40 variants per size.
- Covers sparse/dense graph patterns and parallel predicates; compares CSR collection with adjacency collection for every candidate relation.
- Keeps traversal-order verification separate: this differential test compares predicate membership, while P10-1437 asserts the CSR ordering contract.
- Validation is pending. The previous Actions run failed all jobs without step records, and logs were unavailable; do not interpret it as a confirmed source failure or a passing run.

## P10-1439 — CSR structural invariant checks

- Added test-only validation of CSR offset shape, boundaries, monotonicity, and buffer bounds.
- Verified every predicate ID is valid, belongs to its relation-pair bucket, and occurs exactly twice in the directed CSR representation.
- Applied checks to the deterministic graph family; no production hot-path validation overhead added.
- CI validation is pending.

## P10-1440 — Prefix validity and density-threshold boundary

- Corrected the deterministic differential-test prefix generator to guarantee unique relation IDs; it alternates forward/reverse unique permutations. The prior generator could repeat IDs for non-coprime seed/relation-count pairs, which violated the DP prefix invariant and made the adjacency bit-mask oracle semantically different.
- Added exhaustive dispatch-boundary checks for every represented-pair count at relation counts 3–12, including odd possible-pair totals.
- CI remains blocked before job steps start; no test pass is claimed.

## P10-1441 — Join-size-aware CSR density benchmark matrix

- Expanded density benchmarks across 6, 8, 10, and 12 relations.
- Covers 25%, 50%, 75%, and 100% pair coverage, with one and four parallel predicates per represented pair.
- Compares adjacency collection with hybrid selection including density check and CSR build cost; the benchmark explicitly does not claim to model amortization across multiple DP expansions.
- Benchmark execution is pending because current Actions runs fail before job steps start.

## P10-1442 — Amortized CSR index reuse benchmark

- Added an amortized benchmark comparing adjacency collection with CSR construction once per simulated optimizer invocation and repeated index reuse.
- Matrix covers relation counts 6/8/10/12, pair densities 25/50/75/100%, parallel predicate counts 1/4, and 1/4/16 collection expansions.
- Benchmark setup includes CSR build in the timed invocation and reuses the same index for subsequent expansions; no timing result is claimed before runner execution.
- Recent Actions failures include the runner smoke job with zero reported steps, so CI startup remains an infrastructure blocker requiring investigation.

## P10-1443 — Realistic candidate expansion matrix

- Replaced the single fixed candidate/prefix benchmark workload with deterministic candidate expansion cases covering every candidate and short/intermediate/full unique prefixes.
- Added differential result-set validation for all expansion cases across relation count, density, and parallel-edge dimensions.
- Amortized benchmark now builds CSR once and reuses it across the complete expansion sweep; no performance conclusions are claimed until measured.
- CI validation remains blocked before runner assignment; no test pass is claimed.

## P10-1444 — CSR storage accounting and allocation benchmark

- Added an exact structural storage-accounting test for CSR offsets and predicate-ID backing arrays across relation counts and parallel-edge multiplicities.
- Added a build/allocation benchmark across relation count, pair coverage, and parallel predicate count.
- Documented the payload formula as `(relationCount² + 1 + 2 × predicateCount) × sizeof(int)`; this excludes slice headers and allocator metadata and makes no unsupported comparison with adjacency allocation.
- Execution remains unverified because GitHub Actions jobs terminate before runner assignment.

## P10-1445 — End-to-end Join optimizer density benchmark

- Added a benchmark for the public `OptimizeInnerJoinOrder` API across relation counts 6/8/10/12, pair coverage 50/75/100%, and parallel predicate counts 1/4.
- This captures validation, statistics preparation, index selection/build, DP search, and plan construction together; it complements lower-level CSR collection/build benchmarks and does not claim to isolate CSR's causal contribution.
- 25% density is excluded from this end-to-end matrix because the smallest generated graphs are disconnected at that density.
- Benchmark execution remains pending a functioning Actions runner; no performance claims are made.

## P10-1446 — Predicate permutation stability

- Added an optimizer-level regression test using a connected four-relation graph above the CSR density threshold.
- Rotates predicate order and reverses endpoint/key orientation while asserting stable selected relation order, estimated work, and per-step row estimates.
- This validates externally visible plan stability without asserting internal collection order or diagnostic-counter identity.
- Test execution remains pending a functioning CI runner; no pass is claimed.

## P10-1447 — Sparse Adjacency plan stability

- Added a six-relation sparse chain fixture (5 of 15 possible relation pairs) that explicitly asserts Adjacency fallback selection.
- Each edge includes two key predicates to exercise parallel/composite predicates while rotating input order and endpoint direction.
- Verifies stable relation order, estimated work, and per-step row estimates. Together with P10-1446, both CSR and Adjacency dispatch paths now have optimizer-level permutation tests.
- Execution remains pending a functioning CI runner; no pass is claimed.


## P10-1500 — No-op histogram merge fast path

- Added a zero-event fast path to compact histogram merging. It returns a detached copy of the existing histogram without allocating compact event lists or entering the merge cursor loop.
- Added regression coverage for backing-array isolation, input immutability, and empty histograms.
- Added allocation-reporting benchmarks for 0, 1, 128, and 4096 histogram buckets.
- Focused/full tests, race detector, vet, and benchmark execution remain pending a functioning Go runner; no pass or performance gain is claimed.


## P10-1501 — Fully canceled histogram delta fast path

- Added an exact multiset-equality check for removed and added frequency counts before constructing merge scratch slices.
- When every frequency has identical removal and addition multiplicity, return a detached clone of the original histogram and skip sorting/merge work.
- Zero multiplicities are rejected before the fast path can return, preserving existing validation behavior.
- Added regression coverage for detached ownership, unchanged values, and zero-count rejection, plus allocation benchmarks at 1/8/128/1024 distinct frequencies.
- Tests and benchmarks have not yet been executed successfully on a functioning Go runner; no pass or performance gain is claimed.


## P10-1502 — Empty pending histogram finalization

- Batch event cancellation may leave allocated but empty per-vector removal/addition maps. Finalization now skips those entries instead of invoking the detached-copy merge fast path.
- This preserves the original immutable histogram backing array and avoids a full histogram clone when all batch events cancel online.
- Added a regression test for backing-array identity, maximum-frequency stability, and statistics validity; added allocation benchmarks for 1/8/128/1024 vectors.
- CI execution remains unverified; no pass or measured performance gain is claimed.


## P10-1503 — Public no-op statistics delta fast path

- After validating the current snapshot, the public detached-update API now validates the complete zero-row delta shape and clones the snapshot once, bypassing per-vector mutation and histogram maintenance.
- The shortcut rejects missing/extra vectors and non-empty frequency changes, and preserves deep detached ownership of distributions, histograms, and complete-key-vector slices.
- Added regression tests for deep isolation and unknown-vector rejection, plus allocation benchmarks for 1/8/64 complete key vectors.
- CI execution and benchmark measurements remain pending a functioning runner; no pass or speedup is claimed.


## P10-1504 — Ordered delta batch failure atomicity

- Added a catalog-level regression that applies one valid delta, then fails a later delta after the first key vector has already changed the private workspace.
- Verifies the failed batch leaves the original revision, source version, and full statistics payload unchanged and publishes no target source version.
- Retries a valid batch against the same original revision to prove aborted workspace state does not leak into the catalog or poison subsequent updates.
- This validates the existing private-workspace/discard-on-error transaction boundary; no production mutation was required. CI execution remains unverified because Actions jobs have not reached runner steps.


## P10-1505 — Randomized delta differential against full rebuild

- Added a deterministic randomized oracle with seed 1505, 120 independent starting datasets, 12 successive mutation steps per dataset, and three complete key vectors (single-column, composite, and three-column).
- Each step generates actual removed rows and inserted rows, aggregates exact per-vector token multiplicities, applies the incremental statistics delta, and independently rebuilds all statistics from the resulting row set.
- Compares the entire statistics structure, including row count, exact token distributions, distinct counts, maximum frequencies, descending histograms, and complete key vectors; validates every intermediate result.
- This is source-level regression coverage only. GitHub Actions runner startup and actual Go test execution remain outstanding.


## P10-1506 — Randomized catalog batch differential against row-level rebuild

- Added a second deterministic differential oracle specifically for `JoinStatisticsCatalog.ApplyDeltasAndPublish`, using seed 1506 across 40 scenarios and 64 ordered deltas per scenario.
- Generated source rows carry three independent complete key vectors: single-column, composite, and three-column. Each ordered delta is aggregated from actual inserted/deleted rows, including zero-change steps and multi-row changes.
- Compares the catalog's deferred-histogram batch publication with an independent full rebuild from the final row set. The sequential public delta API is also checked against the same row-level oracle to triangulate failures.
- Verifies every final snapshot with `ValidateTableJoinStatistics` and confirms the retained base revision remains unchanged after publication.
- This is test-source coverage only. CI currently fails before runner steps; no Go test pass is claimed.


## P10-1507 — Atomic batch publication under concurrent readers

- Added a concurrent reader stress test around 240 successive two-delta catalog batch publications, with ten readers repeatedly retrieving the currently advertised source version.
- Readers validate each detached snapshot, check the row count expected for its source version, sum every complete key vector's token frequencies, and mutate their returned copy to verify catalog isolation.
- Version advertisement uses an atomic counter; readers tolerate the legitimate cache miss window between loading a version and a concurrent publication, but any successful read must be a complete, self-consistent snapshot.
- The test checks the final version and row count after all publications. Race-detector and ordinary test execution remain unverified because CI jobs still fail before runner steps.


## P10-1508 — Replacement, invalidation and eviction races

- Added a deterministic-state concurrency race test repeated across 128 fresh catalogs: `PublishIfRevision` competes with `InvalidateRevision` for the same old revision. The only accepted outcomes are invalidation winning with a clean CAS miss, or replacement winning while stale invalidation leaves the new snapshot intact.
- The invalidation-wins branch retries publication and checks revision advancement, ensuring failed compare-and-publish does not publish a partial snapshot.
- Added concurrent multi-name publication, delayed source-version/revision invalidation, reads, usage inspection, sorted-name inspection, and FIFO eviction pressure. A locked invariant checker recomputes retained bytes from entries and checks revision/order validity and both capacity limits.
- These tests are committed but not yet executed locally or by CI; passing status is not claimed.


## P10-1550 — Signature workspace shape-transition correctness

- Added a regression that reuses one `joinOrderSignatureWorkspace` across empty, dense, sparse, singleton, and empty-map states.
- The fixture includes separator-heavy keys/values, exact value-frequency maps, and an orphan maximum-frequency entry; each iteration compares the reusable workspace output with the fresh `joinOrderStateSignature` encoder.
- Added the P10-1550 acceptance record to `docs/DEVELOPMENT_PLAN.md`.
- Validation is pending: the latest observed Actions run had five jobs with `runner_id=0` and no steps, and the P10-1550 commit currently has no reported status checks. No test, race, vet, or benchmark pass is claimed.


## P10-1551 — Signature workspace shape-transition benchmark

- Added `BenchmarkJoinOrderSignatureWorkspaceShapeTransitions`, comparing fresh workspace creation for each state against one workspace reused through a fixed empty/singleton/medium/dense/sparse/empty sequence.
- The sequence includes orphan maximum-frequency keys and exact value-frequency distributions; benchmark reports allocations for both paths.
- This is measurement infrastructure only. No production behavior changed and no performance improvement is claimed until repeated benchmark samples are collected.
- Go benchmark, focused tests, race detector, and vet remain unverified because a functioning CI runner is not available.


## P10-1552 — Frontier candidate signature cache validation

- Added a candidate-source regression that prepares the optional signature cache, computes one candidate, reuses the same workspace on a different candidate shape, and verifies both cached signatures remain stable.
- Added a three-pass benchmark contrasting recomputation with the existing opt-in per-candidate cache.
- The cache remains opt-in; no production call path was changed and no performance claim is made.
- Validation remains pending because the observed Actions jobs fail before runner allocation (`runner_id=0`, no steps).


## P10-1553 — Frontier per-key index allocation

- Pre-sized the cardinality-reservation `byKey` winner index from the first candidate's distinct/max-frequency key counts. This targets the common case where candidates in one DP stage share a statistics-key shape and avoids repeated map growth.
- The map remains dynamically growable; a regression covers a first candidate without statistics followed by a candidate introducing a high-NDV key, ensuring the capacity hint cannot suppress later keys.
- This is a bounded allocation optimization only; no benchmark result or speedup is claimed. CI runner allocation remains unavailable (`runner_id=0`, zero steps).


## P10-1554 — Cardinality reservation key-shape benchmark

- Added `BenchmarkJoinOrderFrontierCardinalityReserveKeyShapes`, comparing 128 candidates with eight shared keys against 128 candidates with disjoint per-candidate keys. Both exercise the actual 48-entry bounded frontier reservation path and report allocations.
- The benchmark is measurement infrastructure; no allocation or latency improvement is claimed until a Go runner produces samples.


## P10-1555 — Single-lookup NDV and skew signal collection

- Combined the NDV and skew winner updates in the cardinality-reservation candidate pass. For each distinct key, the implementation now loads its `keyWinners` value once, evaluates both independent signals, and writes the value back only if a winner changed.
- The previous skew eligibility rule is retained: zero frequency, zero NDV, or zero rows cannot produce a skew candidate. Max-frequency-only keys without a corresponding NDV remain ignored.
- Added a bounded-frontier regression that forces the highest-NDV and least-skew representatives to differ, while also protecting the smallest-row candidate.
- This is an algorithmic reduction in per-key map accesses, not a measured speedup claim. Runtime tests and allocation/latency benchmarks remain pending a functioning Go runner.


## P10-1556 — Compact continuation signature index

- Replaced the temporary `map[string]joinOrderDPRankedState` with `map[string]int`. The reusable continuation slice now owns the candidate records; duplicate signatures update the existing indexed slot, preserving the previous last-winner behavior.
- The same index and slice are cleared/reused between NDV and Skew stages. Their independent sorting and reservation order remain unchanged.
- Added a regression where one candidate provides the preferred continuation for multiple future keys, ensuring it is retained once and can displace ordinary Top-K while preserving the minimum-row candidate.
- This reduces the size of temporary map values and removes the map-to-slice copy pass by construction; actual allocation/latency impact remains unmeasured pending a functioning Go runner.


## P10-1557 — Generic continuation sorting

- Replaced both NDV and Skew continuation sorts with `slices.SortFunc`, available under this repository's Go 1.22 module target. The comparator delegates to the same existing `less` relation, preserving work/stable-rank/signature ordering and leaving the two reservation phases separate.
- Added `BenchmarkJoinOrderFrontierContinuationSort`, comparing the previous `sort.Slice` pattern with `slices.SortFunc` over 1,024 ranked candidates and reporting allocations.
- This removes the reflection-based sort adapter from these two hot paths by construction; no speedup or allocation reduction is claimed until benchmark results are available.


## P10-1558 — Single-pass comparator and scale benchmarks

- The continuation sort now uses a dedicated three-way comparator. It checks work once, relation order once, and signature once; the previous adapter called the boolean `less` comparator in both directions when deciding a non-equal result.
- Heap and reservation code retain the original boolean `less` function, so this change is limited to the two continuation sort operations.
- Expanded `BenchmarkJoinOrderFrontierContinuationSort` to 128/512/1,024/2,048/8,192 candidates. Both benchmark variants use identical work, relation-order, and signature tie-breaking.
- This reduces comparator-level repeated work by construction; runtime impact remains unmeasured because CI has not allocated a runner.


## P10-1559 — Reservation winner signature reuse

- Reworked the cardinality-reservation scan to retain source indexes for strongest-confidence, smallest-row, per-key NDV, and per-key least-skew winners. This avoids copying complete ranked-state values into every key-winner record.
- Added a lazy, source-indexed signature cache for reservation winners only. The cache is allocated only when an input candidate lacks a precomputed signature, and it grows only for candidates actually selected as reservation winners or needed for tie-breaking.
- The cached signature is reused by candidate tie-breaks, continuation deduplication, and reservation admission. The change deliberately avoids a second O(N) signature array.
- Added TestJoinOrderFrontierReservationCachesSelectedStateSignatures and BenchmarkJoinOrderFrontierReservationSelectedSignatures with 128 candidates and 4/16/64/256 future keys.
- This structurally prevents repeated signature encoding when the same candidate wins multiple key reservations. Runtime and allocation effects remain unmeasured pending a functioning CI runner.


## P10-1560 — Reservation signature cache lifecycle and differential coverage

- Next, validate the P10-1559 selected-source-index signature cache against an independent reference reservation implementation across generated overlapping/disjoint key domains, empty-statistics candidates, duplicate signatures, and tie cases.
- Explicitly test the lazy-cache boundary and workspace reuse across NDV/Skew phases; benchmark sparse-winner and many-winner workloads to quantify the allocation trade-off.
- No production behavior or performance claim is changed by this planning entry. Focused/full tests, race detector, vet, and repeated benchmarks remain unverified until a functioning Go runner is available.


## P10-1561 — Signature workspace reuse regression coverage

- Added `runtime/table_join_order_frontier_signature_workspace_reuse_test.go` with deterministic mixed-statistics fixtures, duplicate source states, alternating NDV/Skew reservation modes, changing frontier capacities, and reused-vs-fresh-vs-no-workspace result comparisons.
- Added a source-state mutation regression case to detect stale source-index signature reuse after a candidate changes between calls.
- The test commit is pushed; GitHub Actions must complete before treating the test as passing. No benchmark or performance claim is made in this task.


## P10-1562 — Signature identity and lazy-cache contract tests

- Added `runtime/table_join_order_frontier_signature_cache_test.go` covering deterministic signature identity across map insertion orders, nested value-frequency maps, workspace reuse, and mutation-sensitive recomputation.
- Added direct contract coverage for the candidate-source signature cache: explicit preparation allocates the cache without eagerly computing every candidate signature; first access populates only that index.
- CI validation remains pending. Current Actions jobs have been failing before runner allocation (runner ID 0, no steps); workflow logs endpoint currently returns a missing-log artifact response, so this is not evidence of a Go test failure or a successful run.


## P10-1563 — Reservation signature winner-density benchmarks

- Added `runtime/table_join_order_frontier_signature_winner_density_bench_test.go` with 128 candidates, four future-key cardinalities (4/16/64/256), and sparse-vs-many winner distributions. Setup is excluded from the timed region; reservation and signature work are included.
- No benchmark numbers are claimed because GitHub Actions is still failing before any runner starts. Run repeated `go test ./runtime -run '^$' -bench 'BenchmarkJoinOrderFrontierReservationSignatureWinnerDensity' -benchmem -count=5` once a working Go runner is available.


## P10-1564 — Independent reservation reference differential

- Added `runtime/table_join_order_frontier_reservation_reference_test.go`. Its reference path uses full candidate scans, sorted key domains, and a simple linear eviction search rather than the optimized source-index winner map or indexed eviction heap.
- The deterministic matrix covers 64 generated candidate sets, overlapping/sparse statistics keys, missing keys, exact duplicate signatures, confidence and row-count ties, NDV/Skew winners, and baseline protection. It compares complete retained maps, including state flags, for both ranked and raw-state sources.
- Capacities 3/4/6 exercise the small-frontier linear reservation path; capacities 34/36/40 exercise the indexed-heap path.
- Validation is not yet complete: the GitHub Actions jobs continue to fail before runner allocation (runner ID 0 and zero steps). A local clone/test attempt was also blocked because this execution environment cannot resolve github.com. No passing-test claim is made.


## P10-1565 — Reservation permutation and sparse-skew differential

- Extended the generated independent-reference fixtures so some candidates have NDV data without a corresponding max-frequency observation; these candidates remain valid NDV winners but are ineligible for skew reservations.
- Added deterministic input shuffles for each scenario/capacity/baseline combination. The optimized reservation result must match the unshuffled result and the independent reference run over the permuted input.
- The matrix still spans both the linear and indexed-heap eviction implementations. Test execution remains pending: GitHub Actions jobs are failing before runner allocation (runner ID 0, zero steps), and this environment cannot resolve github.com for a local clone. No correctness result is claimed yet.


## P10-1566 — Event-level eviction heap oracle

- Added `runtime/table_join_order_frontier_eviction_heap_oracle_test.go`. For 48 deterministic candidate sets and both baseline modes, the test compares every heap `popWorst` event against a fresh linear scan of eligible candidates.
- The test also exercises explicit signature removals (modeling a reservation becoming protected), confirms baseline candidates are excluded from eviction, checks missing and empty removals, and validates heap ordering plus the signature-to-index map after every mutation.
- This supplements the end-to-end Reservation Reference differential: it isolates heap maintenance and identifies the exact event if the heap diverges from the simple oracle. Execution remains pending because current Actions jobs fail before runner allocation (runner ID 0, zero steps); no test pass is claimed.


## P10-1567 — Reservation protection lifecycle

- Extended the eviction-heap oracle tests with a targeted lifecycle scenario: baseline candidates are never indexed as evictable; a winner is removed once; duplicate winner signals are harmless; and an empty eligible set yields no eviction victim.
- This isolates the heap-side protection transition and baseline exclusion used by Reservation. End-to-end final-frontier/reference tests from P10-1564/1565 remain complementary; this test does not claim to expose or compare internal production reservation events.
- CI execution remains pending because the latest workflow jobs fail before runner allocation (runner ID 0, zero steps). No passing test result is claimed.


## P10-1568 — Cross-stage reservation winner precedence

- Added `TestJoinOrderReservationCrossStageWinnerPrecedence` with deliberately distinct Confidence/Smallest Rows, NDV, and Skew winner candidates, plus sparse frequency evidence that is valid for NDV but invalid for Skew.
- The differential test covers capacities 3/6 (linear reservation path) and 34/36 (indexed heap path), baseline protection on/off, deterministic input permutations, and independent reference agreement.
- This tests cross-stage interactions and candidate-order stability without claiming internal event tracing of the production reservation closure. CI/local execution remains unverified; no test pass is claimed.


## P10-1569 — Skew ratio arithmetic boundary oracle

- Added `runtime/table_join_order_skew_ratio_oracle_test.go`. The test compares `compareJoinOrderSkewRatio` against an independent `math/big` cross-product implementation, avoiding reuse of the production 192-bit multiplication logic.
- Coverage includes equal and near-equal ratios, maximum/near-maximum uint64 values, large powers of two, zero arithmetic operands, and 512 deterministic mixed random cases. Zero operands here validate the comparator's arithmetic identity; reservation eligibility still separately rejects zero rows/NDV/frequency for skew winners.
- Tests have been authored but not executed in this environment. CI execution must be confirmed before claiming a pass.


## P10-1570 — Duplicate reservation winners and sparse-statistics boundaries

- Extended `runtime/table_join_order_frontier_reservation_reference_test.go` with a 40-candidate, nine-key scenario. One candidate wins NDV across all keys and another wins low-skew across all keys, directly exercising cross-key signature deduplication.
- Added zero-row, zero-NDV, zero-frequency, and extreme uint64 statistics. The production result is compared against the independent full-scan reference across linear/heap capacities, baseline protection modes, and deterministic input permutations.
- The separate P10-1569 `math/big` oracle independently validates the exact skew-ratio arithmetic. Tests are authored but not executed locally; latest CI must be checked for runner availability.

## P10-1571 — Sparse selected-signature reuse for every candidate source

- Extended the reservation-local selected-signature cache to state-backed sources without a signature workspace or prepared bounded source-index cache. Previously, only ranked sources populated this sparse fallback, so a state-backed winner could be re-encoded when it won multiple keys or appeared in both NDV and Skew reservation passes.
- The cache remains lazy and winner-only: it is allocated only when a selected candidate has no precomputed signature, and stores only selected source indexes rather than an O(N) signature array.
- Existing state-source differential/workspace-reuse coverage and no-workspace allocation benchmarks exercise the affected path.
- Validation remains pending. The latest observed Actions runs fail before runner allocation (runner_id=0, zero steps); no Go test, race, vet, or benchmark pass is claimed.

## P10-1572 — Make sparse reservation signatures effective without Workspace

- Fixed the no-Workspace state-backed path: the selected-winner helper previously called `source.at`, which eagerly generated a signature and bypassed the helper's sparse memoization branch. It now reads `source.stateAt` directly and computes/caches only a missing selected signature.
- Kept the cache sparse and avoided extra map allocation for precomputed ranked signatures and Workspace-backed sources, which already have their own memoization.
- Extended `TestJoinOrderCardinalityReservationMatchesIndependentReference` so each scenario/capacity/baseline combination also compares a state-backed source without Workspace against the independent full-scan reference.
- Validation is pending. Do not interpret GitHub Actions failures with runner_id=0 and zero steps as Go test failures or passes.

## P10-1573 — Preserve bounded signature-cache reuse during reservation

- Fixed reservation signature lookup to consult `source.signatureCache` via `source.at(index)` when the first retention pass has prepared and populated the bounded source-index cache. The previous direct `stateAt` path bypassed that cache and could recompute a winner's signature.
- The lookup order now preserves precomputed Ranked signatures, then the bounded source cache, then Workspace memoization, and finally the sparse winner-only fallback for large state-backed sources.
- Existing `TestJoinOrderCardinalityReservationMatchesIndependentReference` covers state-backed sources without Workspace over capacities on both sides of the bounded-cache threshold, comparing each result with the independent full-scan reference. Existing bounded-cache benchmarks cover candidate counts around the threshold.
- Validation remains pending; recent Actions jobs still fail before runner allocation (`runner_id=0`, zero steps). No test, race, vet, or benchmark pass is claimed.

## P10-1574 — Large-source reservation stress coverage

- Added `TestJoinOrderReservationLargeCandidateSourcesWithoutWorkspace` for 128, 256, 512, and 1024 state-backed candidates. The production path runs without Workspace or a prepared bounded signature cache; the independent reference uses pre-ranked candidates with precomputed signatures so it does not share that lookup path.
- Each size exercises 12 future equality keys, overlapping high-NDV/low-skew winners, stable-rank tie breaks, capacities 16 and 64, and baseline protection both enabled and disabled. Every retained result is compared with the independent full-scan reference.
- This is coverage expansion, not a measured performance claim. Validation is pending because recent GitHub Actions jobs terminate before runner allocation (`runner_id=0`, zero steps).

## P10-1575 — Reservation candidate-scale benchmarks

- Added `BenchmarkJoinOrderFrontierReservationCandidateScale`: candidate counts 128/256/512/1024, key counts 4/32, sparse-winner versus many-winner distributions, and reused-Workspace versus no-Workspace paths. The frontier limit is fixed at 32; fixture construction is outside the timed region and allocation reporting is enabled.
- The matrix is designed to expose scaling and allocation changes across the bounded-cache threshold and larger sparse-winner workloads. No performance conclusion is recorded until repeated benchmark samples are collected.
- GitHub Actions remains unable to allocate runners in the latest observed run (`runner_id=0`, zero steps); benchmark and test execution are therefore unverified.

## P10-1576 — High-cardinality reservation allocation coverage

- Extended `BenchmarkJoinOrderFrontierReservationCandidateScale` to 4, 32, 128, and 256 future equality keys while retaining candidate counts 128/256/512/1024, sparse/many-winner distributions, and reused-Workspace/no-Workspace modes.
- This increases pressure on `byKey`, `bySignature`, and continuation storage without changing production behavior. Fixture setup remains outside the timed region; `ReportAllocs` remains enabled.
- No allocation or latency improvement is claimed. The latest Actions runs still fail before runner allocation (`runner_id=0`, zero steps), so the expanded benchmark and tests are pending execution.

## P10-1577 — High-key cardinality differential coverage

- Added TestJoinOrderReservationHighKeyCardinalityMatchesReference for 128/512 candidates and 32/128/256 future equality keys. It exercises no-Workspace state-backed production lookup, overlapping per-key winners, stable-rank tie handling, and both baseline-protection modes at capacities 16/64.
- Every production result is compared with the independent full-scan reference using precomputed reference signatures. This adds correctness coverage before considering an index-only continuation representation.
- The test and benchmark matrix have not yet been executed successfully; no production representation or performance claim is changed.

## P10-1578 — Continuation representation benchmark

- Added `BenchmarkJoinOrderContinuationRepresentation` to compare full `joinOrderDPRankedState` continuation slices against compact `int` source-index slices at 128/512/1024 candidates. Both use the same stable candidate comparator; fixtures and signatures are prepared outside the timed region and both report allocations.
- This is an isolated representation benchmark, not a production change. The index variant reads the same precomputed ranked record by index during comparisons, so the benchmark exposes storage/sort costs without conflating signature generation.
- No winner is selected until repeated benchmark results are available. Existing high-key independent-reference tests remain the correctness gate for any future production change.

## P10-1579 — Continuation index-sort equivalence

- Added `TestJoinOrderContinuationIndexSortMatchesRankedSort` alongside the isolated benchmark. It compares the sorted signature sequence from full ranked records and compact source indexes for 1, 2, 128, 512, and 1024 candidates, using the same work/order/signature comparator.
- The fixture deliberately gives each candidate a unique signature so the test checks exact ordering rather than relying on unspecified ordering among comparator-equal elements. Existing reservation differential tests remain responsible for duplicate-winner and stable-rank semantics.
- No production representation change was made. CI/benchmark evidence is still required before selecting an implementation.

## P10-1580 — Stable-rank and duplicate-signature continuation coverage

- Added `TestJoinOrderContinuationIndexSortStableRankAndDuplicateSignatures`. It uses a non-identity stable-rank mapping, repeated identical candidate states/signatures, and verifies index-sorted output against ranked-record sorting, including signature multiplicity and comparator monotonicity.
- Extended `BenchmarkJoinOrderContinuationRepresentation` with `compact_indexes_source_lookup`, which sorts indexes while retrieving ranked candidates through `joinOrderFrontierCandidateSource.stateAt`. This adds the source indirection absent from the direct-index microbenchmark.
- Production reservation code remains unchanged. No benchmark winner or performance claim is made until runner-backed measurements are available.


## P10-1581 — Continuation source-lookup differential coverage

- Added `TestJoinOrderContinuationSourceLookupMatchesRankedSort` for empty, singleton, two-entry, medium, and larger candidate sets. It compares compact source-index sorting through `joinOrderFrontierCandidateSource.stateAt` with a separately sorted ranked-state reference.
- The test uses a non-identity stable-rank mapping and generated work/statistics values; it also checks index bounds, index uniqueness/completeness, comparator monotonicity, and the final signature sequence.
- This closes a gap between the direct ranked-slice/index microbenchmark and the source-indirection benchmark path. It does not change the production representation or claim a performance win.
- Validation remains pending. The latest observed push workflow for the preceding HEAD completed with failure across five jobs; job details did not expose executable steps, so this is not evidence of a specific Go test failure. Run focused tests, full tests, race, vet, and repeated benchmarks when a runner can execute them.


## P10-1582 — Continuation comparator ordering laws

- Added `TestJoinOrderContinuationComparatorLawsAcrossGeneratedCandidates` over 257 deterministic generated candidates with a non-identity stable-rank mapping.
- Checks reflexivity, pairwise antisymmetry, sampled transitivity, and exact pairwise comparator equivalence between source-backed lookup and pre-ranked candidate records.
- The test targets a critical prerequisite for sorting compact indexes: the comparator must define a consistent ordering independent of operand direction and source representation.
- No production code or representation changed. Validation is pending until GitHub Actions can execute Go jobs; no performance claim is made.


## P10-1583 — Canonical frontier ordering and larger continuation benchmarks

- Added `compareJoinOrderDPStateRank` for the primary work/relation-order dimensions and `compareJoinOrderDPRankedState` for the complete deterministic ordering including signature tie-breaks.
- Reused the canonical comparator in the Top-K frontier scan and the continuation reservation path. The reservation path deliberately keeps signature generation lazy: signatures are computed only when work and stable relation order tie, preserving the previous fast path for non-tied candidates.
- Extended `BenchmarkJoinOrderContinuationRepresentation` to 2,048, 4,096, and 8,192 candidates in addition to the existing sizes. The benchmark compares full ranked records, compact indexes, and compact indexes with source lookup.
- The comparator-law test now exercises the production comparator instead of a test-local duplicate, so future ordering changes are checked against the same code used by frontier retention.
- Production ordering was refactored without changing its intended precedence: estimated work, stable relation order (when supplied; otherwise local relation order), then signature.
- Validation and performance measurements remain pending; GitHub Actions must execute the Go jobs before this change is treated as verified. No performance improvement is claimed without benchmark results.


## P10-1584 — Diagnostic frontier ranking uses compact indexes

- Replaced the diagnostics-only shallow copy of the full `[]joinOrderDPRankedState` candidate slice with a `[]int` index slice sorted through the original candidate storage.
- The rank-by-signature map and candidate-decision emission retain the same ordering and first-rank semantics, including duplicate signatures; the production comparator is reused directly.
- This removes O(N) ranked-state struct copying from the explain/diagnostics path. It still allocates O(N) integer indexes and the rank map, so this is a representation/traffic reduction rather than a zero-allocation claim.
- Added `BenchmarkJoinOrderDiagnosticRankRepresentation` at 128, 512, 2,048, and 8,192 candidates to compare copied-state sorting against index sorting with allocation reporting.
- Validation and benchmark measurements remain pending. The implementation is not considered verified until Go tests, race checks, and the benchmark execute successfully in CI or a local Go environment.


## P10-1585 — Isolated compact diagnostic rank construction

- Extracted diagnostic candidate ranking into `rankJoinOrderFrontierCandidateIndexes`, keeping the compact `[]int` ordering and first-rank-per-signature behavior in one production helper.
- The explain path now consumes the helper's signature-rank map directly and discards the index ordering after rank construction; this makes the actual memory lifetime explicit and avoids retaining a second ordered view while emitting candidate decisions.
- Added `TestJoinOrderDiagnosticCompactRankHelperPreservesFirstDuplicateRank`: validates index coverage/uniqueness, comparator monotonicity under a non-identity stable-rank map, and exact first-rank behavior for duplicate signatures.
- The preceding push workflow for P10-1584 was reported failed, but GitHub returned empty step lists for all five jobs and its log download endpoint returned 404. This indicates the failure cannot currently be attributed to a Go compilation or test assertion; it remains unresolved and must not be described as a passing CI run.
- No performance result is claimed. Benchmark and Go validation remain pending.


## P10-1586 — Share immutable input exact-frequency histograms

- Removed the per-relation deep copy of `KeyFrequencyByValue` buckets when seeding the Join DP state. The planner only reads caller-provided histogram buckets; exact join outputs are separately allocated and then treated as immutable, so copying every input bucket duplicated memory and allocation work without providing branch isolation.
- Kept the DP-owned outer `valueFrequency` index map: it maps relation/key identities to the shared immutable bucket maps and can be extended independently for derived equality classes.
- Added `TestOptimizeInnerJoinOrderDoesNotMutateSharedInputHistograms` across a three-relation exact-frequency chain to guard the read-only input contract.
- Added `BenchmarkJoinOrderExactHistogramInputSharing` for 64, 1,024, and 8,192 buckets with allocation reporting; measurements still need an executable Go runner.
- This is a targeted removal of O(total input histogram buckets) startup copying. It does not make the caller's maps safe for concurrent mutation; callers must not mutate relation statistics during planning.
- Validation remains pending. No CI success or measured performance gain is claimed.


## P10-1587 — Measure persistent statistics overlays before adoption

- Kept the production DP-state representation unchanged: `distinct` and `maxFrequency` remain immutable parent maps with a lazy copy-on-first-write branch map. The current implementation already clones at most once per statistics map per transition; replacing it with an overlay would affect direct map iteration, signatures, Pareto grouping, and reservation logic.
- Added a benchmark-only parent-plus-delta overlay probe with explicit lookup, presence, and materialization operations. The benchmark compares current copy-on-write cloning against overlay lookup and overlay materialization at parent sizes 128, 1,024, and 8,192, with 4 and 16 updates.
- Added `TestJoinOrderStatsOverlayProbePreservesParentAndZeroValuePresence` to cover overridden values, newly added zero values, inherited zero values, missing keys, materialization, and parent immutability.
- The probe is intentionally not wired into production. Overlay lookup may avoid cloning, but signature generation and map-wide statistics operations can force materialization or add per-key parent/delta probes. Adoption requires end-to-end planner benchmarks, not an isolated allocation claim.
- Go tests and benchmark execution remain pending; no performance result is claimed.


## P10-1588 — Avoid over-reserving duplicate frequency-stat keys

- The Copy-on-Write branch map for maximum-frequency statistics previously reserved `len(MaxKeyFrequency) + len(KeyFrequencyHistogram)`. These metadata sources often contain the same key identities, so this could reserve capacity for duplicate keys that are never inserted.
- Added `joinOrderMaxFrequencyStatsCapacity` to count the union of key identities, and compute that capacity once per candidate transition before the lazy map clone.
- Added `TestJoinOrderMaxFrequencyStatsCapacityCountsUniqueKeys` for overlapping, disjoint, and empty metadata sets.
- This reduces capacity overestimation without changing the map contents, key presence, estimates, or branch-isolation behavior. The overlay remains benchmark-only pending end-to-end evidence.
- Validation is still pending. The P10-1587 workflow reported all five jobs failed, but GitHub exposed no step summaries and each job-log request returned 404; no Go-specific failure cause could be confirmed.


## P10-1589 — Strengthen statistics branch-isolation coverage and CI diagnosis

- Extended Copy-on-Write tests to cover inherited zero-valued keys and newly introduced zero-valued keys. The assertions verify that a no-op zero write keeps parent sharing, while inserting a new zero entry creates an isolated branch and preserves key presence.
- Added a dense row-cap benchmark alongside the sparse-update benchmark. It compares Copy-on-Write with an overlay that builds a full delta and materializes the merged statistics map, at parent sizes 128, 1,024, and 8,192. This exposes the case where an overlay can lose its sparse-update advantage because row capping touches most inherited entries.
- Corrected the existing Copy-on-Write helper tests to pass the current explicit capacity argument; this mismatch was found while tracing the recent CI failures.
- CI diagnostics: the latest workflow completed in approximately four seconds, with all five jobs (including the runner-only smoke test) marked failed. GitHub returned no job step summaries, and log downloads returned 404. Because even the independent runner smoke job failed before exposing steps, the evidence points to a workflow/runner execution problem rather than isolating a Go test failure; this remains unconfirmed.
- No Go test or benchmark execution is claimed. The production Overlay decision remains deferred until reproducible benchmark data and CI diagnostics are available.


## P10-1590 — Reuse sorted-key storage in Join DP state signatures

- Removed the separate `valueKeys` scratch slice from `joinOrderSignatureWorkspace`. The signature encoder now sorts and encodes the statistics-key domain first, clears that populated prefix, then reuses the same backing slice for the `valueFrequency` key domain. The two domains remain independently sorted and encoded in their original sections.
- Builder capacity estimation now accounts for value-distribution key lengths directly from the immutable map, so it does not need to retain a second sorted-key slice before encoding.
- Added `TestJoinOrderStateSignatureWorkspaceReuseMatchesFreshEncoding`, covering multi-key distributions, singleton distributions, empty states, orphan max-frequency entries, repeated workspace reuse, and cleanup of populated scratch references.
- Added `BenchmarkJoinOrderStateSignatureWorkspaceReuse` for 4, 16, and 64 keys, comparing a reused workspace with fresh per-call workspaces across states containing both statistics maps and exact value distributions.
- Signature bytes and map-key semantics are intended to remain unchanged; no hash-only identity or collision-sensitive shortcut was introduced. Go tests and benchmark measurements have not yet been run in this environment.


## P10-1591 — Reduce state-signature Builder over-allocation

- Tightened the capacity estimate in `joinOrderSignatureWorkspace.signature`: removed a redundant per-statistics-key allowance and stopped counting the singleton `valueFrequency` key twice. Each statistics key, value-distribution key, and bucket value now contributes one explicit length-plus-overhead estimate.
- Signature serialization, ordering, and state identity remain unchanged; only the initial Builder capacity estimate changes. The Builder can still grow if unusually long lineage metadata exceeds the conservative base allowance.
- Added `TestJoinOrderStateSignatureIndependentOfMapInsertionOrder`, which constructs equivalent maps in opposite insertion orders and checks canonical signature equality across distinct keys, max-frequency-only keys, and value buckets.
- Extended `BenchmarkJoinOrderStateSignatureWorkspaceReuse` with the singleton-key case to exercise the separate fast path.
- Go tests and allocation benchmarks have not yet been executed in this environment; no measured allocation reduction is claimed.
