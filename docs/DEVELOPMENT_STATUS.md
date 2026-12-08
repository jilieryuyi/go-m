## P10-792 — Join → Project → Filter predicate dependency byte-budget recovery

- Added a transient byte-budget regression for a nested lazy predicate dependency after Join → Project.
- Verifies the thunk remains retryable, the Join input row is retained, and a fresh EvaluationContext completes the predicate without reacquiring the source row.
- Verifies the successful nested thunk is memoized for later output reads, followed by clean EOF and exactly-once Close. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-792.md`.
- Local execution remains unverified; no push-triggered workflow run or commit status was returned for the exact HEAD.

## P10-791 — Join → Project → Filter predicate cancellation recovery

- Added a cancellation/retry regression for a nested lazy predicate dependency after Join → Project.
- The nested thunk cancels the first consumer context while returning a value. The test asserts the source row, completed thunk result, and committed predicate are retained; a healthy retry returns the row without repeating the predicate, thunk, or source acquisition.
- Verifies clean EOF and exactly-once upstream Close. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-791.md`.
- Local execution remains unverified; exact-HEAD CI is required.

## P10-790 — Join → Project → Filter dependency and lazy-field semantics

- Added a three-row Join → Project → Filter regression. Project retains the predicate key and an unrelated lazy payload; Filter accepts only the middle row.
- Verifies predicate dependency access, zero payload forcing during filtering/output production, exactly one payload evaluation when explicitly read, no evaluation for rejected rows, clean EOF, and exactly-once Close.
- Test-only; no production/API/dependency/StandardLibraryVersion change. Task record: `docs/P10-790.md`.
- Local execution remains unverified; exact-HEAD CI is required.

## P10-789 — Multi-row Join → Filter → Project lazy-field demand

- Added a three-row Join → Filter → Project regression: first and third rows are rejected; only the retained middle row's projected payload thunk may run.
- Verifies rejected payloads remain unforced, accepted payload is evaluated once, output is correct, upstream reaches EOF, and Close runs exactly once.
- Test-only; no production/API/dependency/StandardLibraryVersion change. Task record: `docs/P10-789.md`.
- Local execution remains unverified; exact-HEAD CI is required.

## P10-788 — Join → Filter → Project lazy-field demand

- Added a Join → Filter → Project regression proving a row rejected by Filter does not force an unrelated lazy field selected by Project.
- Asserts one predicate call, zero payload-thunk calls, source exhaustion, and exactly-once Close.
- Test-only; no production/API/dependency/StandardLibraryVersion change. Task record: `docs/P10-788.md`.
- Local execution remains unverified; exact-HEAD CI is required.

## P10-787 — RightOuter multi-match Join → Filter match-state semantics

- Added RightOuter multi-match coverage: two probe rows match one build row; Filter rejects one and retains one while explicitly accepting any erroneous unmatched-tail re-emission.
- Verifies a matched build row is not re-emitted as unmatched because a downstream Filter rejected one joined output.
- Test-only; no production/API/dependency/StandardLibraryVersion change. Task record: `docs/P10-787.md`.
- Actions currently fail rapidly across all jobs and logs are unavailable; local Go validation remains unverified.
