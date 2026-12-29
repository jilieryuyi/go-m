# Development Rules

These rules govern ongoing implementation work in this repository. They are intended to keep development cumulative, reviewable, and aligned with the project's goal of a broadly compatible, dependency-free Power Query M implementation in Go.

## 1. Deliver complete capability chains

- Organize work around a coherent user-visible capability or subsystem, not around isolated one-line patches or commit count.
- A feature batch should include the complete path through the relevant layers: language/API registration, runtime representation, execution/iteration behavior, error and cancellation semantics, tests, and documentation.
- Trace adjacent consumers and producers before changing a representation. Preserve composability with existing List, Record, Table, evaluator, and host APIs.
- Prefer one cohesive implementation with focused commits over many tiny follow-up commits. Split commits only where it improves review or isolates a meaningful dependency.
- Do not claim a feature is complete while its normal composition paths, edge cases, or resource lifecycle are still unaddressed. Record explicit limitations.

## 2. Required end-of-batch project update

Every development batch must finish by updating the repository and the user with:

1. **Batch result:** capability chain delivered, important files/interfaces changed, and observable behavior.
2. **Overall project progress:** estimated whole-project completion percentage, current phase completion, and a concise breakdown by major capability area.
3. **Remaining work:** highest-impact unfinished acceptance criteria, known compatibility gaps, and risks.
4. **Validation:** exact commands actually run, their results, and any checks not run. Never infer passing tests from code review, successful commits, or an empty CI status.
5. **Repository state:** latest commit SHA, documentation updates, and the next cohesive batch.

The progress report is mandatory even when the batch is small, blocked, or contains only a repair. In those cases explain why the overall estimate changed or did not change.

## 3. Progress measurement

- Report two distinct measures: **whole-project completion** and **current workstream/milestone completion**. Never present the latter as the former.
- Whole-project progress is an engineering estimate against the project's stated end goal, not a count of commits, changed lines, files, or implemented API names.
- Maintain a capability inventory covering at least: lexer/grammar, AST/parser, semantic analysis, evaluator/value/lazy runtime, standard library, Table/query engine, compatibility/conformance, host integration, and release hardening.
- Estimate each area against documented acceptance criteria. Weight areas by their importance to the full M implementation and disclose the weighting/assumptions when presenting a baseline or materially revising it.
- Distinguish implemented foundations from specification-conformant behavior. An API existing does not mean its semantics are complete.
- Use a range or mark confidence as low when evidence is incomplete. Do not imply a precise measurement where no full conformance inventory exists.
- Update `docs/PROJECT_PROGRESS.md` whenever a meaningful milestone is completed or the estimate changes materially. Keep `docs/DEVELOPMENT_STATUS.md` as the detailed implementation log.

## 4. Quality and compatibility gates

- Preserve public Go API compatibility unless a breaking change is explicitly approved and documented.
- Keep the runtime dependency-free: use the Go standard library only; do not embed another language runtime or rely on external parser engines.
- Test both direct APIs and M source-level integration where applicable.
- Include positive, negative, boundary, lazy-demand, cancellation, repeatability, and composition tests for execution pipelines.
- Run `gofmt`, `go test ./...`, `go test -race ./...`, and `go vet ./...` when a Go environment is available. Report each command separately; do not state that checks passed unless actually executed on the reported commit.
- On Windows PowerShell, first change to the module directory (for example, `Set-Location D:\github\go-m`) and then run `go vet ./...`. Do not pass `/` as the package pattern: Git for Windows may resolve it to its installation root, which is not the Go module. A bare `go vet` checks only the current directory and can report `no Go files` when the module root has no Go source files.
- The module root currently contains `go.mod` but no Go source package. Therefore bare `go list` (which lists only `.`) can report `no Go files in D:\github\go-m`; this is expected package-selection behavior, not a repository or compiler failure. To enumerate the module packages, run `go list ./...`; to inspect the runtime package, run `go list ./runtime`. Use the same `./...` package pattern for module-wide vet and tests.
- When Windows `link.exe` reports that a content-addressed file under `GOCACHE` is missing during test-binary linking (especially across multiple packages), classify it as a build-cache/environment failure until proven otherwise; do not modify application code to address it. First stop concurrent Go builds and any cache-cleanup process, record `go env GOCACHE GOMOD GOOS GOARCH`, and verify the reported cache path. Then switch the current PowerShell session to a fresh, dedicated absolute cache directory (for example `$env:GOCACHE = Join-Path $env:LOCALAPPDATA 'go-build-go-m'`), create it, and retry with package build parallelism limited (`go test ./... -p 1 -json -timeout=300s`). If that succeeds, investigate the old cache directory for external cleanup, antivirus/quarantine, disk, or concurrent `go clean -cache` interference. Never delete or clean a cache while Go processes are using it; `go clean -cache` is a deliberate reset only after all Go processes have stopped.
- If a Go command reports that a standard-library package such as `go/scanner` is not in std and points into `GOROOT` (for example, `C:\\Program Files\\Go\\src\\go\\scanner`), treat the Go SDK installation/root as suspect independently of project code and GOCACHE. Record `go version`, `go env GOROOT GOTOOLDIR GOCACHE`, `Get-Command go -All`, and `where.exe go`; verify the exact reported directory with `Test-Path (Join-Path (go env GOROOT) 'src\\go\\scanner')` and inspect the installed `src\\go` tree. If the package is absent or `go` resolves to an unintended installation, install/repair the official Go distribution for the intended version/architecture and remove stale PATH/GOROOT overrides; do not copy individual standard-library directories from another installation or patch project imports. Open a new PowerShell session after repair, confirm `go version` and `GOROOT`, then validate `go list ./...` and `go test ./... -p 1` using an explicitly assigned fresh GOCACHE. Note that `go test` runs vet by default, so a `vet.exe` import-cache failure can prevent package testing before any test executes.
- Check the exact final commit's CI status and workflow runs. An empty result means no reported run, not a pass.
- Update `docs/DEVELOPMENT_PLAN.md`, `docs/DEVELOPMENT_STATUS.md`, and relevant feature/conformance documentation in the same batch.

## 5. Lazy and streaming execution requirements

- Do not force full list/table length merely to construct an iterator or execute a prefix operation.
- Make eager/materializing boundaries explicit, including operations whose semantics require the tail, total cardinality, global ordering, or whole-input aggregation.
- Preserve error timing: an unrequested item or field must not fail an operation that does not demand it.
- Preserve cancellation propagation, repeatable iteration contracts, and iterator close behavior.
- Treat schema inference, lazy field evaluation, and row validation as separate concerns. Document when schema discovery necessarily demands source data.

## 6. User-facing reporting format

At the end of every development response, provide:

- **本轮交付**
- **整体开发进度**（percentage or justified range, with estimate confidence）
- **分领域进度**（major capability areas and what remains）
- **验证结果**（passed/failed/not run, without ambiguity）
- **最新提交**
- **下一完整功能链**

If there is insufficient evidence to revise the percentage, retain the previous estimate and say what evidence is needed. Do not omit the progress report.


### Resource ownership and lazy conversion rules
- Classify each adapter by ownership before adding lifecycle abstractions: a Table iterator adapter owns a closable source; a pure List cursor or lazy Record field thunk does not automatically own an external resource.
- A transient evaluation failure may be retried only after cleanup succeeds. If cleanup fails, preserve both errors (so `errors.Is`/`errors.As` can find each), mark the adapter terminal, and do not reopen its source.
- EOF is a cleanup boundary: a `Close()` failure must be returned, not silently converted into normal exhaustion.
- Tests for lazy adapters must cover retry under a fresh consumer context, cleanup failure, EOF cleanup failure, exactly-once close, and source reopen counts where applicable.
- Do not mark a lifecycle milestone accepted until formatting, full unit tests, pinned Unicode verification, the configured lexer fuzz campaign, vet, race detection, and exact-HEAD CI are complete.


### Retryable lazy progress rules
- A lazy adapter that consumes a stateful/dynamic source in multiple steps must checkpoint every successfully completed source step before attempting the next one.
- On transient cancellation, deadline, or budget failure, retry must resume from the first unconsumed item; it must neither repeat already-completed work nor advance past the item whose read failed.
- Do not use a single boolean to represent a partially completed multi-item phase. Use an explicit monotonic cursor/count or a transactional state update.
- Regression tests must interrupt after a non-zero partial prefix, retry the same lazy result with a fresh context, and assert exact output order and absence of dropped/duplicated items.


- Test retry semantics through composed M expressions as well as direct runtime adapters. A fix at one lazy layer is not accepted until cancellation/budget failures are exercised through at least one nested consumer pipeline and exact output order is asserted.


### Concurrent lazy-list consumption rules
- A dynamic list generator's indexed cache is the synchronization boundary: concurrent `ListItem` calls may share one generator and must observe a single ordered prefix with no duplicate production.
- A `ListIterator` is a mutable cursor and is single-consumer. Do not concurrently call `Next`/ `NextWithContext` or `Remaining` on the same iterator; create independent iterators when multiple consumers need traversal.
- Separate iterators over the same immutable dynamic list may run concurrently because the shared generator serializes indexed production and memoizes the prefix.
- Never hold a new adapter-level lock across user callbacks without first auditing reentrancy and lock ordering. Prefer synchronization at the shared cache boundary.
- Race tests must cover concurrent indexed reads, separate iterator cursors, exact item ordering, and exactly-once generator production.


### Consumer context isolation
- Cancellation, deadline, and evaluation-budget failures belong to the consuming evaluation context and must not be memoized as permanent source failures.
- A failed consumer must not poison another independent iterator over the same dynamic list. Verify that a healthy consumer can reuse already cached prefix items and continue generating the suffix.
- Test context isolation at the iterator boundary, not only by constructing a fresh pipeline; preserve the same underlying lazy source across consumers.


### Evaluation-budget isolation
- Row/byte budgets are scoped to each consuming EvaluationContext, not stored as permanent dynamic-source failures.
- When one iterator exhausts its budget while extending a shared dynamic-list cache, another iterator with a fresh/larger context must reuse the cached prefix and continue from the first unconsumed source item.
- Assert both the observable error class and exactly-once source production; do not treat a budget failure as EOF or a terminal source error.


### Resumable higher-order list adapters
- A dynamic adapter must checkpoint each source item it has consumed until all callbacks needed to produce that output item succeed.
- `List.TransformMany` must retain an outer item when its collection transform fails and retain an inner item when its result transform fails; retries must not silently advance either iterator.
- Iterator reads inside a lazy adapter must use the active consumer EvaluationContext (`NextWithContext`), not the construction-time context.

## CI and generated test source integrity

- Never treat a test as delivered until the exact committed file has passed gofmt and the Go parser; escaped source fragments such as literal `\\n` or `\\t` in import blocks are not valid Go formatting.
- After writing tests through an API or generated patch, inspect the committed file's first lines and run the formatting/unit-test workflow before extending the same test file.
- When CI fails before Unit tests, record the failed stage and do not infer anything about runtime behavior from that run.

## Resumable higher-order list adapters

- Any dynamic higher-order adapter that reads an iterator and then invokes a user callback must retain the consumed input until the callback succeeds. This applies to List.Transform as well as TransformMany; retries must not advance the source cursor twice.
- State-machine generators must make callback commit points explicit. For List.Generate, a successful next callback advances state once; a later condition/selector retry must reuse that state rather than rerun next. A failed next callback must leave the previous state pending for retry.
- Add nested M-source tests across adapter boundaries, not only isolated adapter unit tests.


### Batch sizing and progress synchronization (mandatory)
- Continue work directly on `main` unless the user explicitly requests another branch strategy.
- Prefer a complete vertical slice that includes public registration, execution semantics, edge cases, source-level tests, standard-library versioning, and synchronized plan/status/conformance documentation.
- Avoid stopping after a narrow implementation fragment when adjacent acceptance criteria can be completed safely in the same batch.
- Every user-facing continuation must report the exact resulting HEAD, current workstream status, whole-project estimate (without inflating it for API count), and the actual validation/CI state.


## Automatic commit and push after changes
- After all code or documentation changes are complete, automatically create a git commit and push it to the configured remote without waiting for an additional prompt.
- Commit only files related to the completed change; never include unrelated working-tree changes, secrets, credentials, or temporary/generated artifacts.
- Push the current branch to `origin` with `git push origin HEAD` (or `git push -u origin <branch>` when the branch has no upstream). Use the repository's configured remote when `origin` differs, and state the remote and branch in the completion report.
- Do not force-push or rewrite shared history. If validation, commit, or push fails, report the exact command and error instead of claiming the push succeeded.


### CI runner interruption handling
- A workflow exit code 143 accompanied by a runner shutdown signal is an interrupted run, not a Go test failure. Record completed package/step results and leave later test stages explicitly unverified.
- Do not repeatedly push commits while a long-running test job is active merely to poll progress; inspect the exact run and logs before deciding whether to retry.


### Table conversion and schema round-trip rules
- Row and column conversion functions must preserve the table schema's column order; do not derive order from map iteration or incidental record storage.
- FromRows must validate every row against one stable width and validate explicit schema width before constructing records.
- FromColumns must preserve column order and row order. When source columns have unequal lengths, pad missing cells with null; validate explicit typed schemas against those synthesized values rather than silently coercing them.
- Round-trip tests must cover both row-list and column-list directions, empty tables, empty columns, ragged inputs, and schema/type failures.
- Table traversal helpers must close iterators and surface close failures alongside any primary traversal error.


### Typed table construction regression rules
- FromRows and FromColumns must preserve table-type column types and optional-field metadata.
- All constructed rows must pass through the shared context-aware table constructor; do not bypass schema validation in conversion helpers.
- Optional fields may be normalized to null according to the runtime's table representation, but non-optional typed columns must not silently accept incompatible nulls or values.
- Keep regression coverage for empty typed tables, typed value mismatch, ragged column padding and optional columns.


## CI interruption handling

A workflow job exit code 143 accompanied by an explicit runner shutdown signal is recorded as an interrupted validation attempt, not as a test assertion failure and not as a passing run. Retry the exact commit where possible. If a retry produces a deterministic test/build failure, inspect the job log and fix that failure before broadening the next implementation batch. Report formatting, unit tests, fuzz, vet/static analysis and race status independently.


### Culture-sensitive conversion rules
- Never silently ignore a non-empty Culture argument. Either apply a documented culture or reject it before opening a lazy source.
- Validate grouping separators rather than deleting all punctuation indiscriminately; malformed groups must not turn into plausible but incorrect numbers.
- Preserve exact numeric values through the rational representation.
- Do not claim date/time support by changing only schema labels. Temporal conversions require dedicated runtime value semantics, formatting, equality, ordering and serialization coverage.


### Windows Go command path and vet invocation
- Run module-wide Go commands from the repository root and use package patterns, not a filesystem-root argument: `go vet ./...`, `go test ./...`, and `go list ./...`.
- Do not use `go vet /` on Windows shells. In Git Bash/MSYS, the leading slash can resolve to the Git installation root (for example, `C:\\Program Files\\Git`), which is not the Go module and can produce `no Go files`. This is a command-path/working-directory error, not a vet finding.
- Before module-wide validation, verify `Get-Location` (PowerShell) or `pwd` (POSIX shell) is the checked-out repository root and that `go.mod` exists there. Use `go env GOMOD` to confirm the selected module. A successful command invocation still does not imply vet is clean unless the command completes with exit code 0.


### Windows Go SDK integrity and standard-library resolution
- Treat errors such as `package errors is not in std`, `package unsafe is not in std`, or standard-library paths under `GOROOT\\src` reported as not in std as Go SDK integrity/configuration failures until proven otherwise. These are foundational packages; do not modify project imports to work around them.
- Verify the selected installation is a complete official Go distribution: `go version`, `go env GOROOT GOTOOLDIR GOMOD GOCACHE`, and existence of representative directories including `src\\errors`, `src\\unsafe`, `src\\bufio`, `src\\unicode\\utf8`, `src\\internal\\runtime\\syscall\\windows`, and `src\\crypto\\internal\\fips140\\check`.
- Remove stale `GOROOT` overrides and duplicate/obsolete Go entries from PATH, reinstall or repair the complete matching Windows amd64 SDK, and start a fresh shell. Never assemble a Go SDK by copying selected standard-library directories from another release.
- After SDK integrity is verified, use an isolated cache for the repository, e.g. `$env:GOCACHE = Join-Path $env:LOCALAPPDATA 'go-build-go-m'`. If cache archive paths still disappear, investigate concurrent Go processes, cleanup utilities, antivirus/quarantine and disk health. Do not clear a cache while Go processes are active.


### Table iterator EOF cleanup retry ownership
- Treat each public Next call that reaches EOF as one cleanup demand. Do not run hidden retry loops or consume multiple child Close attempts while propagating the same EOF result through wrappers.
- If a validating child already attempted EOF cleanup during Next, preserve its cleanup-only diagnostic and ownership handle; do not issue another child cleanup attempt in the parent Next.
- If the parent itself performs EOF cleanup, make at most one attempt. When cleanup remains pending, return the diagnostic without promoting it to a terminal operation error and retain the child handle.
- A later explicit Close is a distinct retry boundary. Repeated explicit Close calls may each make one attempt; detach the child only after cleanup is confirmed complete.
- Regression tests must cover both a single failed EOF cleanup followed by a successful explicit Close, and multiple failed explicit Close attempts before eventual success. Verify attempt counts and ensure a subsequent input is not opened while prior cleanup remains pending.


### Combine cleanup-only EOF handoff distinction
- A cleanup-only EOF marker does not by itself prove that a child Close attempt occurred during Next.
- Inspect explicit Next-close provenance. If a descendant already attempted Close during the current Next demand, do not issue another attempt in that demand; retain ownership for a later explicit Close.
- If no descendant Close attempt occurred, Combine owns one cleanup attempt before advancing to the next input. Advance only when the child is detached and cleanup is confirmed complete. Retain ownership on a failed or still-pending cleanup.
- Cover both cases with attempt-count assertions: child-owned Next-close handoff and cleanup-only EOF marker without prior Close.


### Table.ToList default-combiner test fixtures
- The default `Table.ToList` combiner joins row cells as text; every cell must be a text value. It does not implicitly stringify numbers or other M values.
- Tests targeting Table.ToList byte-budget accounting or successful default conversion must use text-only row fixtures, or provide an explicit combiner when testing another value type.
- Keep a separate regression asserting that a non-text cell is rejected with `ErrTypeMismatch`; do not weaken production type validation merely to make a budget test reach its intended assertion.


### Multi-row Table.ToList budget fixtures
- Every cell passed to the default `Table.ToList` text combiner must be a text value, including all rows in multi-row budget tests.
- When a budget test intends to reach a later result item, ensure each earlier and current row is valid for the default combiner; otherwise `ErrTypeMismatch` masks the intended budget boundary.
- Keep non-text rejection covered separately; do not add implicit coercion to the production combiner.


### Exact peak-budget assertions for table conversions
- An exact-budget test must account for every simultaneously live allocation, including temporary schema lookup indexes and schema/type snapshots as well as retained output capacity.
- Distinguish peak budget from post-success retained bytes. If temporary staging is released before return, assert that the context retains only the output reservation after success.
- Include a one-byte-below-peak case where practical; assert `ErrEvaluationByteLimit` and complete rollback of unpublished output and temporary staging.
- Do not weaken production accounting or change budget helpers merely to preserve a test limit that omits a documented temporary allocation.


### Table.ToList schema and peak scratch accounting
- Table schemas are immutable after table construction. Read-only conversions may use the table-owned schema directly; do not require a detached schema snapshot or lookup index unless the implementation actually allocates one.
- Budget tests for a lazy table must include iterator-owned schema-validation reservations that remain live while the current row is converted.
- For CSV quoting peak tests, account for all simultaneously live owners: iterator staging, extracted row values, parts slice, doubled-quote replacement, quoted intermediate, and retained output. Assert one-byte-below rejection and exact-peak success, then verify temporary reservations are released while retained output remains charged.
- When implementation removes a temporary allocation, update the test to assert the new no-allocation behavior rather than preserving an obsolete failure expectation.


### Table.ToList CSV field assertions
- Test CSV field encoding by extracting the result list item and its raw text value; do not compare the container's `Value.String()` rendering when the intended assertion concerns CSV contents.
- Distinguish CSV field quoting (surrounding quotes for delimiters and doubled embedded quotes) from the M-value display escaping used by `Value.String()`. Keep exact raw field assertions and independent peak-budget assertions.


### List range and split output-budget boundaries
- Budget regression tests must use limits derived from the implementation's documented accounting model, not stale historical constants. For the range mutation helpers, assert the 24-byte logical output-slot charge; for List.Split, include both outer page slots and page backing slots using `unsafe.Sizeof(Value{})`.
- Prefer a one-byte-below rejection plus exact-budget success for each operation, and assert failed reservations roll back to zero while successful operations retain exactly the expected charge.


### Focused test selection must execute at least one test
- Before recording a focused test command as useful validation, verify its `-run` regular expression against the actual top-level `TestXxx` function names in the target package.
- A `go test` exit code of zero accompanied by `[no tests to run]` is not test coverage and must be recorded as an ineffective selection, not a passing regression suite.
- Prefer an explicit alternation of confirmed top-level test names for narrow regression clusters; avoid guessing test names from production API names (for example, a `List.Split` API does not imply a top-level test named `TestListSplit`).
- When a focused selection is expanded, keep it limited to the related behavior and use a reasonable timeout; investigate unrelated full-suite timeouts separately.


## 2026-12-30 — List.Split budget fixture correction

The full-suite log showed `TestListSplitReservesOnlyOwnedPageAndOuterBuffers` rejecting a 192-byte budget while the implementation correctly requested 3,072 bytes. The test had incorrectly used eight 24-byte logical slots for actual `[]Value` allocations. It now derives the charge from `unsafe.Sizeof(Value{})` and checks both one-byte-below rollback and exact-budget success. This is a test-only correction; the focused test has not yet been run by the user. Assistant did not execute Go commands. No coverage/race/fuzz/benchmark data.

Next test (planned, not executed): `go test ./runtime -run '^(TestListSplitReservesOnlyOwnedPageAndOuterBuffers|TestListRangeAndSplitChargeOutputStorage)$' -count=1 -v -timeout=60s`.
