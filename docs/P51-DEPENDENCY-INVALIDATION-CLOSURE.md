# P51 — Dependency-driven invalidation closure

Date: 2026-12-05

## Purpose

The semantic dependency graph already records which section members reference which declarations. Incremental evaluation needs the reverse query: when a member changes, which cached values may now be stale?

## API added

- `(*DependencyGraph).DependentsOf(member)` returns direct consumers of a dependency.
- `(*DependencyGraph).AffectedByChanges(changed...)` returns the transitive reverse-dependency closure, including changed members present in the graph.

Both methods:
- ignore nil and unknown members;
- deduplicate results;
- return members in deterministic source order;
- terminate on cyclic dependency graphs.

The implementation deliberately does not claim to evaluate members or preserve cached values. It supplies the invalidation boundary for a future evaluator/session cache.

## Tests added

- direct reverse-edge lookup;
- transitive invalidation through a chain and fan-in;
- duplicate and nil changed inputs;
- unrelated member isolation;
- cycle termination and deterministic ordering.

## Validation status

Source and tests were committed to `main`. The repository's recent Actions runs fail before any job steps execute; the job log endpoint returns BlobNotFound. No local Go test runner was available in this session, so `gofmt`, `go test ./...`, and race tests remain unverified.
