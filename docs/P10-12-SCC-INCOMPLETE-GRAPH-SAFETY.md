# P10-12 — SCC traversal over incomplete dependency graphs

Tarjan SCC construction previously assumed every dependency target had a non-nil node record in the same graph. That assumption is valid for graphs produced by the normal builder, but not for manually assembled, partially recovered, or externally modified graph values. A nil member key, nil node record, nil dependency, or dangling dependency could therefore trigger a panic during on-demand dependency ordering.

The SCC traversal now visits only non-nil map keys with non-nil node records and follows only dependency targets that also have non-nil node records in the same snapshot. Invalid edges are ignored for SCC computation; they do not manufacture vertices or cycles. `CyclicComponents` also skips empty or malformed component records rather than reporting them as valid cycles.

Regression coverage includes nil map keys, nil node records, nil and dangling edges, valid cycles alongside dangling edges, dependency-order construction, and malformed cached component data.

Validation commands:
- `go test ./semantic -run 'TestDependencyGraph(SCCIgnoresNilAndDanglingNodes|SCCPreservesCyclesAmongValidNodesWithDanglingEdges|CyclicComponentsSkipsMalformedComponents)'`
- `go test ./semantic`

Execution remains unverified until a GitHub Actions runner executes the jobs. No passing test result is claimed.
