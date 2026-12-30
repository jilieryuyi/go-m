package runtime

import (
	"fmt"
)

// ValidateTableChangeSetAgainstTables verifies that a row delta transforms
// the base snapshot into the final snapshot under unordered multiset semantics.
// Table row order is intentionally ignored; Join statistics depend on row
// multiplicity, not physical row positions.
func ValidateTableChangeSetAgainstTables(change *TableChangeSet, base, final *Table, context *EvaluationContext) error {
	if err := change.Validate(); err != nil {
		return fmt.Errorf("invalid Table ChangeSet: %w", err)
	}
	if base == nil || final == nil {
		return fmt.Errorf("base and final Tables must be non-nil")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if base.Version() != change.BaseVersion {
		return fmt.Errorf("ChangeSet base version %d does not match base Table version %d", change.BaseVersion, base.Version())
	}
	if final.Version() != change.TargetVersion {
		return fmt.Errorf("ChangeSet target version %d does not match final Table version %d", change.TargetVersion, final.Version())
	}
	schemasEqual, err := tableSchemasEqualWithContext(base.Columns(), final.Columns(), context)
	if err != nil {
		return fmt.Errorf("compare Table schemas: %w", err)
	}
	if !schemasEqual {
		return fmt.Errorf("base and final Table schemas differ")
	}
	reverseSchemasEqual, err := tableSchemasEqualWithContext(final.Columns(), base.Columns(), context)
	if err != nil {
		return fmt.Errorf("compare Table schemas: %w", err)
	}
	if !reverseSchemasEqual {
		return fmt.Errorf("base and final Table schemas differ")
	}

	expected := base.Rows()
	for index, removed := range change.RemovedRows {
		var matched bool
		expected, matched, err = removeMatchingTableRow(expected, removed, context)
		if err != nil {
			return fmt.Errorf("match removed row %d: %w", index, err)
		}
		if !matched {
			return fmt.Errorf("removed row %d does not exist in base Table multiset", index)
		}
	}
	expected = append(expected, change.AddedRows...)
	actual := final.Rows()
	if len(expected) != len(actual) {
		return fmt.Errorf("ChangeSet row count %d does not match final Table row count %d", len(expected), len(actual))
	}
	used := make([]bool, len(actual))
	for index, expectedRow := range expected {
		matched := false
		for candidateIndex, actualRow := range actual {
			if used[candidateIndex] {
				continue
			}
			equal, err := valuesEqualWithContext(expectedRow, actualRow, context)
			if err != nil {
				return fmt.Errorf("compare expected row %d with final row %d: %w", index, candidateIndex, err)
			}
			if equal {
				used[candidateIndex] = true
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("ChangeSet result is missing expected row %d from final Table", index)
		}
	}
	return nil
}

func removeMatchingTableRow(rows []Value, target Value, context *EvaluationContext) ([]Value, bool, error) {
	for index, row := range rows {
		equal, err := valuesEqualWithContext(row, target, context)
		if err != nil {
			return rows, false, err
		}
		if equal {
			// Return a detached, shorter slice instead of compacting the input
			// in place. Callers can append additions without retaining a stale
			// row in the original backing array.
			remaining := make([]Value, 0, len(rows)-1)
			remaining = append(remaining, rows[:index]...)
			remaining = append(remaining, rows[index+1:]...)
			return remaining, true, nil
		}
	}
	return rows, false, nil
}
