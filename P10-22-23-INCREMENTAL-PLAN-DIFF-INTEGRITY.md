# P10-22 / P10-23 — Incremental rebuild equivalence and diff integrity

P10-22 adds a sequential edit-transition suite. Each step independently parses the previous and current source, builds both semantic dependency graphs, and creates a lightweight incremental plan. A test-only forward scan computes the expected old-snapshot closure, carries stable identities into the current snapshot, and computes the expected current closure. The plan worklist is compared member-for-member with this independently derived result. The edit sequence covers declaration addition, value modification, dependency rewiring, cycle introduction, declaration removal, and cycle removal.

P10-23 extends IncrementalPlanValidation with DiffMismatch. The validator now recomputes CompareDependencyGraphs(previous, current) and compares its semantic contents with the diff embedded in the plan. Comparison uses stable identities, change kinds, modification flags, edge changes, and ambiguous identities; it deliberately does not compare AST pointer addresses because independent parses produce different AST nodes.

Added tests for a forged plan diff and for equivalent diffs from independent parses. Existing generated plans must continue to pass validation.

Suggested commands:
- go test ./semantic -run 'Test(ValidateIncrementalAnalysisPlanRejectsForgedDiff|ValidateIncrementalAnalysisPlanAcceptsIndependentEquivalentDiff|IncrementalPlansMatchIndependentClosureAcrossEditSequence)'
- go test ./semantic
- go test ./...

GitHub Actions runner provisioning has prevented the repository from executing its Go jobs in recent runs. No test or benchmark pass is claimed.
