package runtime

import "fmt"

// Validate checks the structural invariants required before a TableChangeSet
// can be used as an incremental-update input. It does not prove that the row
// delta matches a particular source table; callers must still validate the
// BaseVersion against their source snapshot.
func (change *TableChangeSet) Validate() error {
	if change == nil {
		return fmt.Errorf("nil Table ChangeSet")
	}
	if change.BaseVersion == 0 {
		return fmt.Errorf("Table ChangeSet base version must be non-zero")
	}
	if change.TargetVersion == 0 || change.TargetVersion <= change.BaseVersion {
		return fmt.Errorf("Table ChangeSet target version %d must be greater than base version %d", change.TargetVersion, change.BaseVersion)
	}
	switch change.Operation {
	case "InsertRows", "ReplaceRows", "RemoveRows":
	default:
		return fmt.Errorf("unsupported Table ChangeSet operation %q", change.Operation)
	}
	for i, row := range change.AddedRows {
		if row.Kind() != KindRecord {
			return fmt.Errorf("Table ChangeSet added row %d: %w: expected record", i, ErrTypeMismatch)
		}
	}
	for i, row := range change.RemovedRows {
		if row.Kind() != KindRecord {
			return fmt.Errorf("Table ChangeSet removed row %d: %w: expected record", i, ErrTypeMismatch)
		}
	}
	switch change.Operation {
	case "InsertRows":
		if len(change.AddedRows) == 0 || len(change.RemovedRows) != 0 {
			return fmt.Errorf("InsertRows ChangeSet requires added rows and no removed rows")
		}
	case "RemoveRows":
		if len(change.RemovedRows) == 0 || len(change.AddedRows) != 0 {
			return fmt.Errorf("RemoveRows ChangeSet requires removed rows and no added rows")
		}
	case "ReplaceRows":
		if len(change.AddedRows) == 0 && len(change.RemovedRows) == 0 {
			return fmt.Errorf("ReplaceRows ChangeSet must contain at least one changed row")
		}
	}
	return nil
}
