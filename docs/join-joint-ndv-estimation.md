# Join optimizer joint-NDV estimation

Multiple equality predicates between the same relation pair are not necessarily independent. Multiplying marginal selectivities can severely underestimate cardinality when columns are correlated.

When a transition has multiple non-redundant scalar equality predicates between the same prior relation and the candidate relation, the optimizer now checks for explicit joint-key NDV statistics on both sides. If both are available, it replaces the product of marginal selectivities with a correction derived from the joint NDV:

- The first equality supplies the baseline denominator: the larger of the two marginal NDVs.
- The combined key vector supplies the joint denominator: the larger of the two joint NDVs.
- The additional correction is baseline NDV divided by joint NDV, bounded so it never increases cardinality.

This handles perfectly correlated and partially correlated key columns without assuming independence. If either side lacks joint NDV, or the predicates span different prior relations, use composite predicates, or otherwise cannot be safely combined, the optimizer retains its existing marginal-independence fallback.

The regression tests cover perfect correlation, partial correlation, and missing joint statistics. This is an estimate based on supplied statistics, not a claim that the optimizer can infer arbitrary cross-column dependence without joint metadata.
