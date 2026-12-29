# P17 — Nested Table/Record bound identity

## Coverage

Extends the Record evidence merge regression coverage into nested container
types. Two upper bounds describe the same Table whose row is a Record and
whose `metadata` field is itself a Record. Both the outer row fields and the
nested Record fields are supplied in opposite declaration orders.

The test merges the bounds in both orders and verifies:
- structural deduplication leaves one upper bound;
- both source paths are retained in deterministic order;
- the nested type fingerprint is unchanged;
- the complete constraint fingerprint is independent of merge and field order.

## Validation status

The regression test is committed. GitHub Actions runner allocation has been
unreliable; no successful execution is claimed until a runner completes the
workflow.
