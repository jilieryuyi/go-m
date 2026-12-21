[object Object]

## 2026-12-21 continuation — P10-2434 Group contract review

- Current main: `eb07465ff8dc98577cd16561fd49b7e360030f66`. Go #25115 / run `50840228339` remains Pending with zero Jobs; #25114 is Queued. There are no current-HEAD logs from which to infer Unit/Race/Fuzz outcomes.
- Existing Group aggregation cancellation tests already verify that a completed callback value is retained before cancellation is observed, that retry does not replay the callback, and that later groups and the underlying source continue correctly.
- Existing Group close tests cover reservation refund retries, stable historical cleanup diagnostics, completed-child detachment, independent source/reservation retry, and nested Equality cleanup. The Join wrapper's detach-on-completed-cleanup behavior is a distinct ownership boundary; the test expectations are not inherently contradictory.
- No production/test source changed; no new test files and no weakened assertions. Continue to prioritize exact-main Race reproduction over speculative lifecycle edits. P10-2434 is 4/6 (67%).
