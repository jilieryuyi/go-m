# P10-124 — Validate plans inside generated graph fuzzing

Date: 2026-12-06

## Changes

- Strengthened `FuzzIncrementalSessionsMatchFullEvaluationAcrossGraphs` so every incremental revision validates its generated plan against the exact session graph snapshot before execution.
- Failure output includes revision and generated source, making minimized fuzz regressions reproducible and diagnosable.
- The fuzz campaign already varies graph size, dependency fan-in/fan-out, literal values, and dependency edges; it also compares incremental results with a fresh full evaluation. This change makes graph-snapshot, SCC partition, dependency-list, and diff-metadata validation part of that same property.

## Scope and validation

Fuzz-test-only change. No runtime API or behavior changes and no third-party dependencies. A passing fuzz campaign has not yet been observed; the repository's recent Actions runs are failing across all jobs without retrievable step logs.
