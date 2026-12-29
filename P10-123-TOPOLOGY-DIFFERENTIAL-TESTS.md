# P10-123 — Topology-changing incremental execution differential tests

Date: 2026-12-06

## Purpose

Existing generated differential tests primarily changed literal values while preserving a fixed dependency topology. This left declaration removal and dependency-edge rewiring underrepresented in end-to-end comparisons against full evaluation.

## Changes

- Added a deterministic generated M program builder whose active declaration set changes across revisions.
- Generated dependencies are restricted to currently active earlier declarations, preserving an acyclic graph while changing edge topology.
- Added a nine-revision differential test that executes incremental plans with varying worker counts and compares every active member value against a fresh full-evaluation session.
- The test validates every generated session-bound plan and explicitly asserts that declaration removals occur.
- Dependency output order is deterministic; random selection is emitted in declaration order.

## Scope and validation

Test-only coverage; no public API or runtime behavior changes and no external dependencies. The test is committed but has not yet been observed passing in GitHub Actions. The preceding P10-122 workflow failed across all jobs without retrievable job logs; no test result is inferred from that failure.
