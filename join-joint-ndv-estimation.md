# Join optimizer joint-NDV estimation

Multiple equality predicates between the same relation pair are not necessarily independent. Multiplying marginal selectivities can severely underestimate cardinality when columns are correlated.

When a transition has multiple non-redundant scalar equality predicates between the same prior relation and the candidate relation, the optimizer now checks for explicit joint-key NDV statistics on both sides. If both are available, it replaces the product of marginal selectivities with a correction derived from the joint NDV:

- The first equality supplies the baseline denominator: the larger of the two marginal NDVs. Paired columns are sorted by prefix-side name before looking up the composite vector, so predicate input order does not change the lookup.
- The combined key vector supplies the joint denominator: the larger of the two joint NDVs.
- The additional correction is baseline NDV divided by joint NDV, bounded so it never increases cardinality.

This handles perfectly correlated and partially correlated key columns without assuming independence. If either side lacks joint NDV, the predicates span different prior relations, use composite predicates, or otherwise cannot be safely combined, the optimizer retains its existing marginal-independence fallback. The prefix-side joint NDV is used only when the prefix is still that single relation; after an earlier join, its original joint distribution may have changed, so a row-capped source statistic is not treated as exact.

The regression tests cover perfect correlation, partial correlation, missing joint statistics, and a multi-stage prefix whose source-side joint distribution is no longer valid. The multi-stage guard is exercised with both predicate orientations, ensuring that swapping the written left/right sides cannot accidentally make stale source statistics eligible. A separate two-relation regression matrix also permutes the equality-predicate order and swaps the written relation orientation, asserting that the composite-statistics lookup produces the same estimate in all cases. The fixture also asserts the expected 200-row result, so identical but incorrect marginal-only fallbacks cannot satisfy the test. This is an estimate based on supplied statistics, not a claim that the optimizer can infer arbitrary cross-column dependence without joint metadata.


A regression test also covers a multi-stage plan where one side of a later join was already joined to another relation. Even if the source relation still has a recorded composite NDV, that statistic is not reused as exact after the prefix has changed. The planner falls back to marginal estimates rather than assuming that source-level correlation survived an earlier join.
