package runtime

import "fmt"

// ComposeTableChangeSets combines a contiguous sequence of immutable row
// deltas into one delta from the first BaseVersion to the final TargetVersion.
//
// Added and removed rows are concatenated independently. This is intentional:
// Table statistics use bag/multiset semantics, so a row added by an earlier
// step and removed by a later step appears once on each side and cancels when
// the aggregate delta is applied. The function does not deduplicate rows.
//
// The returned slices are newly owned. Inputs are never modified.
func ComposeTableChangeSets(changes ...*TableChangeSet) (*TableChangeSet, error) {
	if len(changes) == 0 {
		return nil, fmt.Errorf("cannot compose an empty Table ChangeSet chain")
	}
	first := changes[0]
	if err := first.Validate(); err != nil {
		return nil, fmt.Errorf("Table ChangeSet 0: %w", err)
	}
	result := &TableChangeSet{
		BaseVersion: first.BaseVersion,
		TargetVersion: first.TargetVersion,
		Operation: first.Operation,
		AddedRows: append([]Value(nil), first.AddedRows...),
		RemovedRows: append([]Value(nil), first.RemovedRows...),
	}
	for index := 1; index < len(changes); index++ {
		next := changes[index]
		if err := next.Validate(); err != nil {
			return nil, fmt.Errorf("Table ChangeSet %d: %w", index, err)
		}
		if result.TargetVersion != next.BaseVersion {
			return nil, fmt.Errorf("Table ChangeSet chain is discontinuous at index %d: previous target version %d does not match next base version %d", index, result.TargetVersion, next.BaseVersion)
		}
		result.TargetVersion = next.TargetVersion
		result.AddedRows = append(result.AddedRows, next.AddedRows...)
		result.RemovedRows = append(result.RemovedRows, next.RemovedRows...)
	}
	switch {
	case len(result.AddedRows) > 0 && len(result.RemovedRows) == 0:
		result.Operation = "InsertRows"
	case len(result.AddedRows) == 0 && len(result.RemovedRows) > 0:
		result.Operation = "RemoveRows"
	default:
		result.Operation = "ReplaceRows"
	}
	if err := result.Validate(); err != nil {
		return nil, fmt.Errorf("composed Table ChangeSet: %w", err)
	}
	return result, nil
}
