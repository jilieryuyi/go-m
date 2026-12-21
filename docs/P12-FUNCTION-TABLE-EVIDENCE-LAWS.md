# P12 — Function and Table generic evidence laws

## Scope

This batch extends the structural evidence law suite beyond records. It adds
direct regression tests for Function and Table evidence merging.

## Function evidence

The Function test checks that:

- Parameter-domain intersection is independent of evidence order.
- Different parameter names canonicalize to an unnamed positional parameter.
- A parameter becomes required if either signature requires it.
- Unknown nested callback-result evidence is neutral and can be refined by a
  concrete result type.
- Incompatible concrete return evidence is rejected instead of widening to
  `any`.

Function parameter domains are contravariant. The merger therefore intersects
the accepted domains, while return evidence is merged covariantly.

## Table evidence

The Table test checks commutativity, idempotence, and associativity for table
rows containing disjoint record fields. It also checks canonical field order,
optional-field widening, and row openness.

## Validation status

These are committed regression tests, not a claim that the tests have passed.
The recent Actions failures have occurred before a runner executes workflow
steps. A successful Go 1.22 test run is still required.

## Next

The next semantic step is to test the interaction between nullable wrappers,
record width, and function variance, then exercise those cases through the
constraint worklist rather than only through the merge helper.
