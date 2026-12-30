# Project quality gates — mandatory test and code-quality policy

This policy is mandatory for every change merged into `main`. It applies to the lexer, parser, semantic analysis, runtime, standard library, optimizer, tools, and all future packages.

## Non-negotiable rule

**Every test case must execute successfully. A change is not complete merely because code and tests were committed.** All applicable automated checks must actually run and pass against the exact commit being delivered.

A test result is not considered a pass when it is skipped, not discovered, not started, cancelled, has no trustworthy report, or cannot be inspected. Environment/runner failures must be reported as infrastructure failures and repaired or rerun; they must never be presented as source-level success. Do not weaken, delete, quarantine, or silently skip a failing test to make CI green. Any intentional skip requires a documented reason, a narrowly scoped condition, and an owner/expiry or follow-up issue.

## Required merge gates

1. **Formatting:** every Go file changed by the current push or pull request must pass `gofmt` verification. CI checks formatting; it must not silently rewrite source files. Existing repository-wide formatting debt is tracked separately and must not prevent unrelated tests from running; full-repository formatting can be restored as a gate after that baseline is cleaned up.
2. **Build and unit/integration tests:** `go test -count=1 ./...` must pass for every package. Test output must be retained as a CI artifact or otherwise inspectable.
3. **Race detection:** `go test -race -count=1 ./...` must pass.
4. **Static analysis:** `go vet ./...` must pass.
5. **Fuzz regression campaigns:** every maintained lexer, parser, semantic, runtime, and optimizer fuzz campaign configured in CI must start, complete its configured duration, and pass. Any discovered crash or failing corpus input must be fixed and retained as a regression test.
6. **Generated/pinned data validation:** generators and pinned tables must reproduce committed outputs exactly.
7. **Change-specific tests:** every bug fix or new behavior must include focused regression coverage, including boundary, error, cancellation, cleanup, and concurrency cases where applicable.

## Completion and reporting

- A change may be called **implemented** when the code and relevant tests are committed.
- It may be called **verified** only after all required gates above have completed successfully on the exact resulting commit.
- It may be called **complete** only when verified, and when relevant behavior/compatibility requirements are covered by tests.
- A failed, missing, inaccessible, or step-less CI run is **unverified**, not passed. Diagnose the runner/dispatch problem and rerun; do not infer success from commit creation or workflow dispatch.
- Report the commit SHA, workflow run, each gate's result, and any missing evidence. Never claim a test was run unless its actual result is available.
- Do not merge or advance dependent work on top of a known failing change until the failure is understood and resolved, except for an explicitly isolated infrastructure investigation.

## Developer validation commands

Run these from the repository root before requesting review:

```sh
git diff --name-only -z "$BASE_SHA" "$GITHUB_SHA" -- '*.go' | xargs -0 -r gofmt -l
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
```

A non-empty `gofmt -l` result for changed Go files is a failure. The full-repository baseline may still be audited with `gofmt -l $(git ls-files '*.go')`; its existing debt is not waived, but is tracked independently so it does not suppress the build/test gates. Fuzz campaigns and generated-data validation must also pass as configured in GitHub Actions. For a local environment that cannot execute a required check, state that limitation explicitly and leave the change **unverified** until CI or another reproducible runner supplies passing evidence.

## Dependency and compatibility constraints

All implementation and tests remain pure Go and must preserve the repository's zero-third-party-dependency constraint. Quality gates must not be bypassed to meet a delivery target.
