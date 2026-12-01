# Project Progress

Last assessed: 2026-12-01  
Current baseline: **approximately 38% complete** (working estimate; plausible range 33–43%; low confidence).

This is an engineering-coverage estimate against the full project goal: a broadly compatible, dependency-free Power Query M frontend and runtime in Go. It is **not** a Microsoft compatibility percentage, a test-pass rate, or a count of implemented functions. A substantial amount of specification conformance, compatibility testing, and release hardening remains.

## Capability-weighted estimate

The weights below are a provisional planning model. Scores reflect the presence and maturity of documented foundations, not merely whether an API exists.

| Capability area | Weight | Estimated area completion | Weighted contribution | Main remaining work |
|---|---:|---:|---:|---|
| Lexer and lexical conformance | 15% | 45% | 6.75% | Finish production-by-production audit, long fuzz acceptance, exact spec fixtures |
| AST and parser grammar | 15% | 45% | 6.75% | Complete grammar coverage, recovery, edge cases, grammar-derived conformance fixtures |
| Semantic analysis and type system | 10% | 40% | 4.00% | Broader M type inference, diagnostics, scoping and conformance validation |
| Evaluator, values and lazy runtime | 15% | 55% | 8.25% | Complete evaluation semantics, recursion/error/cycle edge cases, conformance suite |
| Standard library | 10% | 35% | 3.50% | Expand coverage and verify M-compatible argument, null, error, ordering and culture semantics |
| Table and query execution engine | 15% | 55% | 8.25% | Complete source/transform streaming chains, operators, schema semantics, resource lifecycle and M behavior |
| Compatibility and differential conformance | 10% | 5% | 0.50% | Build systematic specification-derived fixtures and differential test corpus |
| Host integration | 5% | 45% | 2.25% | Harden protocol, cancellation, capabilities, value codec, lifecycle and API contracts |
| Release hardening and performance | 5% | 10% | 0.50% | Fuzzing, race testing, benchmarks, profiling, documentation and release gates |
| **Total** | **100%** |  | **40.75%** | |

The table's weighted arithmetic is approximately 41%; the headline 38% applies a conservative uncertainty discount because several area scores are based on implementation records rather than complete conformance audits. Report future estimates as a range until the acceptance inventory is audited end-to-end.

## Current workstream

**P7-18 — List-to-Table streaming integration: approximately 35% complete**

- Initial vertical slice implemented: Table.FromRecords now accepts an M list without materializing the entire list.
- Schema discovery reads the first record's field names only; it does not force that record's field values.
- recordsTableIterator reads and materializes one record at a time and adapts the source to the existing repeatable TableRowIterator contract.
- The resulting table composes with existing lazy table operators such as Table.SelectRows; row counting consumes the stream.
- Added direct runtime tests for lazy schema inference, deferred tail errors, repeatable traversal, and row-level validation; added source-level integration tests.
- Workstream estimate: approximately 35% (low confidence), because the initial lazy source adapter and first composition path are implemented but broad Table operator, resource, and conformance validation remains.
- Remaining: validate full operator composition, context/budget propagation, empty and heterogeneous records, missing-field options, cancellation/close semantics, and compatibility against the M specification.
- Exact-HEAD Go tests, race, vet, formatting, and CI have not been run/confirmed in this environment.

## Estimate interpretation

- The project is not close to full M compatibility merely because the evaluator, standard library, and table engine have broad initial implementations.
- The largest uncertainty is compatibility coverage: the implementation needs systematic grammar/runtime fixtures and differential validation, not only more functions.
- Reassess this baseline after a capability inventory and exact-HEAD validation campaign. Do not increase the overall percentage solely because a large code batch was committed.

- Follow-up hardening: transient cancellation/deadline errors no longer poison the shared dynamic-list cache; a retry with a live context can resume. Full table iterator budget and lifecycle audit remains open.
