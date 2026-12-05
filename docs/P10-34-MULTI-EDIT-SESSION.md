# P10-34 — Multi-edit session stale-plan regression

Added a multi-transition edit-session test. It builds a sequence of five source versions containing value edits, declaration addition, dependency rewiring, and further value changes. For every adjacent pair it derives a plan and verifies the plan accepts that exact source pair. It retains prior plans and verifies each older plan rejects the newly published target snapshot.

This tests the intended lifecycle invariant: plans remain valid for their originating snapshot (and its clone), but become stale when a later independently built snapshot is published, even if some declarations or dependency relationships remain unchanged.
