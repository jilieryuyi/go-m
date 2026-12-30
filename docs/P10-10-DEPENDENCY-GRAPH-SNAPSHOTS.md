# P10-10 — Detached dependency graph snapshots

`DependencyGraph.CloneSnapshot` creates an independent graph container. It copies node records, dependency and edge slices, reverse adjacency lists, stable-identity indexes, SCC components, and the cached dependency-first schedule.

AST declaration pointers and `DependencyEdge.From` AST node pointers remain shared. They are treated as immutable syntax-tree references; copying the AST belongs to the parser/model lifecycle rather than this graph snapshot API.

The API is useful when a consumer needs to retain a graph snapshot while another consumer owns a separate graph container. It is not a zero-copy snapshot and does not prove lower cost than rebuilding. The benchmark `BenchmarkDependencyGraphCloneSnapshot` compares clone cost at 100, 1,000, and 5,000 members.

Validation command:

`go test ./semantic -run 'TestDependencyGraphCloneSnapshot'`

Benchmark command:

`go test ./semantic -bench='DependencyGraphCloneSnapshot' -benchmem`

No execution results are claimed until a CI runner executes these commands.
