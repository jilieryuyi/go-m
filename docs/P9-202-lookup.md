# P9-202 follow-up — Indexed named-parameter lookup

## Change

The shared invocation binder now builds a parameter-name index once per call. Named-argument resolution uses a map lookup rather than scanning every declared parameter for each named argument.

The index keeps the first parameter declaration for a repeated name. Duplicate declarations are a function-signature validation concern and are not re-reported at every invocation; the deterministic first-match behavior avoids map iteration affecting results.

## Complexity

For P parameters and A arguments, named lookup changes from O(A × P) worst-case scanning to O(P + A) expected time. Positional slot assignment remains a forward-only scan.

## Tests

Added a regression test proving that duplicate parameter names resolve deterministically to the first declaration. Existing invocation-binding regression cases cover duplicate supplied arguments, unknown names, excess positionals, nil recovery entries, missing value expressions, and mixed named/positional binding.

## Validation

The implementation and tests are committed. CI runs have been failing across all workflow jobs without exposing job steps or downloadable logs, so this document does not claim a passing test run.
