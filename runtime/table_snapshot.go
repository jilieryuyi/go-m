package runtime

import (
	"fmt"
)

// ColumnsWithContext returns a detached schema snapshot and charges its
// retained storage to the caller's evaluation budget.
func (t *Table) ColumnsWithContext(context *EvaluationContext) ([]TableColumn, error) {
	if t == nil {
		return nil, nil
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if err := reserveTableSchemaBytes(context, int64(len(t.columns)), "Table.Columns snapshot"); err != nil {
		return nil, err
	}
	return cloneTableColumns(t.columns), nil
}

// RowsWithContext returns a detached row-slice snapshot. Values themselves are
// immutable runtime values, so the snapshot owns only the outer slice.
func (t *Table) RowsWithContext(context *EvaluationContext) ([]Value, error) {
	if t == nil {
		return nil, nil
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if err := reserveTableSnapshotSlots(context, int64(len(t.rows)), "Table.Rows snapshot"); err != nil {
		return nil, err
	}
	rows := make([]Value, len(t.rows))
	copy(rows, t.rows)
	return rows, nil
}

func reserveTableSnapshotSlots(context *EvaluationContext, slots int64, operation string) error {
	const bytesPerSlot int64 = 24
	if slots < 0 || slots > int64(^uint64(0)>>1)/bytesPerSlot {
		return fmt.Errorf("%s size overflow", operation)
	}
	if err := context.consumeBytes(slots * bytesPerSlot); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}
