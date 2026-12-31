# P10-19 — SCC partition validation against current topology

`DependencyGraph.Validate` now compares stored SCC membership with a fresh SCC decomposition computed from the current valid dependency edges. This catches structurally complete but semantically incorrect partitions, including independent nodes merged into one component and mutually recursive members split apart.

The cached dependency schedule is checked against the same canonical partition, in addition to membership coverage and dependency-before-consumer ordering. Component list order and member order within each component are intentionally ignored by the partition comparison.

Regression tests cover merged independent components, split cyclic components, and equivalent partitions with different presentation order.

Validation execution remains pending a working CI runner; no passing result is claimed.
