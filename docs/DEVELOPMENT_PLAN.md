[object Object]

## P10-2434 — Group aggregation and cleanup contract cross-check (2026-12-21)

- [x] Recheck Go #25115 / run `50840228339` on exact SHA `eb07465ff8dc98577cd16561fd49b7e360030f66`; it remains Pending with zero jobs. Prior exact-main run #25114 is Queued. The Actions queue still provides no current-head test logs.
- [x] Inspect the existing same-module regression `TestLocalGroupRetainsCompletedAggregationWhenCallbackCancels`: it asserts the callback result is checkpointed before cancellation and invoked exactly once after a healthy retry. The M-source integration regression independently checks the same contract across two groups and source close count.
- [x] Cross-check Group's historical cleanup diagnostic policy against the local close retry matrix and the outer Join close boundary. The outer Join may detach a child after it reports cleanup ownership complete; the Group itself deliberately retains its historical refund diagnostic. These are different API boundaries, not sufficient evidence of a conflicting contract.
- [x] Confirm existing tests already cover Group reservation refund retry, completed-child diagnostic persistence, independent child/reservation retries, nested Equality cleanup, and Group-Filter-Distinct cleanup. No duplicate test file is warranted.
- [ ] Revisit the exact-main Race failure families once a runner starts. Prioritize any failing assertion with its complete test/log context; avoid speculative edits to lifecycle code that already has extensive ownership invariants.
- [ ] Obtain exact-SHA Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke results; fix actionable failures and rerun on the resulting SHA.
- Status: 4/6 checkpoints complete (67%); contract/test coverage review complete, runner-backed validation remains blocked by unallocated queued workflows.
