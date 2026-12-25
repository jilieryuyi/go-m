undefined
## 2026-12-26 continuation — P10-3395 fused Distinct transfer discrepancy

- Re-read current `main` at the start of this continuation: HEAD was `d42084f577f1b51c28bd80a0aa0dcd887b8fd343`, whose commit message is `docs: track Distinct callback transfer boundary refactor`.
- The current `runtime/table_iterator.go` confirms P10-3394 moved comparer callback-token transfer to standalone `distinctTableIterator.Next`; `reserveResource` itself now transfers only `resourceReservation`. Both fused Filter/Project/Distinct wrappers call `reserveResource` directly and do not call standalone Distinct.Next.
- The supplied fresh test output still reports a 768-byte move to the undersized context (original=1664, undersized=768) and a fallback-growth balance of limited=1152/retry=5248. These values do not match the ownership contract asserted by the unchanged tests.
- No production patch was made: the 768-byte token has not yet been attributed to a specific transfer call. Next, trace `retainedByteReservation.Transfer` and the EvaluationContext transfer primitive, then instrument the two existing regression tests at token-owner boundaries. Keep all tests in the existing Runtime files.
- The GitHub repository connection provides source read/write but no local Go execution or git worktree; gofmt, targeted Go tests, and full `go test ./...` were not run in this session. CI ignored; no CI result is used as validation.
- P10-3395: 2/5 (40%). P10-3394 remains 4/6 (67%) with its test/verification checkpoints incomplete.
