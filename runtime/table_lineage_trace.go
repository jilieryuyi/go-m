package runtime

import "fmt"

// TraceColumnLineage returns explicit output-to-source mappings for outputName.
// Ordinary fields follow the recorded plan path. Aggregate outputs return their
// declared SourceColumns as one dependency set. The method never inspects
// predicate or aggregation closures and never infers dependencies.
//
// A plan with multiple children is followed only when exactly one child
// exposes the current source column. If multiple children expose it, the
// lineage is ambiguous and an error is returned rather than selecting an
// arbitrary input.
func (t *Table) TraceColumnLineage(outputName string) ([]ColumnLineage, error) {
	if t == nil {
		return nil, fmt.Errorf("cannot trace lineage on a nil table")
	}
	if outputName == "" {
		return nil, fmt.Errorf("column name must not be empty")
	}

	plan := t.Plan()
	if !containsPlanColumn(plan.OutputColumns, outputName) {
		return nil, fmt.Errorf("unknown output column %q", outputName)
	}

	var result []ColumnLineage
	currentName := outputName
	for {
		var mapping *ColumnLineage
		for i := range plan.ColumnLineage {
			entry := &plan.ColumnLineage[i]
			if entry.OutputName != currentName {
				continue
			}
			if mapping != nil {
				return nil, fmt.Errorf("ambiguous lineage for column %q at plan node %s", currentName, plan.ID)
			}
			mapping = entry
		}
		if mapping != nil {
			result = append(result, *mapping)
			if len(mapping.Sources) > 0 {
				if len(plan.Children) == 0 { return nil, fmt.Errorf("multi-input dependencies for column %q have no source plan", currentName) }
				for _, source := range mapping.Sources {
					if source.InputIndex < 0 || source.InputIndex >= len(plan.Children) { return nil, fmt.Errorf("invalid source input %d for column %q at plan node %s", source.InputIndex, currentName, plan.ID) }
					if !containsPlanColumn(plan.Children[source.InputIndex].OutputColumns, source.ColumnName) { return nil, fmt.Errorf("source column %q is absent from input %d at plan node %s", source.ColumnName, source.InputIndex, plan.ID) }
				}
				break
			}
			if len(mapping.SourceColumns) > 0 {
				if len(plan.Children) == 0 {
					return nil, fmt.Errorf("aggregate dependencies for column %q have no source plan", currentName)
				}
				if mapping.SourceInputIndex < 0 || mapping.SourceInputIndex >= len(plan.Children) {
					return nil, fmt.Errorf("invalid aggregate source input %d for column %q at plan node %s", mapping.SourceInputIndex, currentName, plan.ID)
				}
				for _, sourceColumn := range mapping.SourceColumns {
					if !containsPlanColumn(plan.Children[mapping.SourceInputIndex].OutputColumns, sourceColumn) {
						return nil, fmt.Errorf("aggregate source column %q is absent from input %d at plan node %s", sourceColumn, mapping.SourceInputIndex, plan.ID)
					}
				}
				break
			}
			currentName = mapping.SourceName
		}

		if len(plan.Children) == 0 {
			break
		}
		childIndex := -1
		if mapping != nil {
			// Explicit source-input metadata resolves multi-input operators
			// without guessing from duplicate column names.
			childIndex = mapping.SourceInputIndex
			if childIndex < 0 || childIndex >= len(plan.Children) {
				return nil, fmt.Errorf("invalid source input %d for column %q at plan node %s", childIndex, currentName, plan.ID)
			}
			if !containsPlanColumn(plan.Children[childIndex].OutputColumns, currentName) {
				return nil, fmt.Errorf("source column %q is absent from input %d at plan node %s", currentName, childIndex, plan.ID)
			}
		} else {
			for i := range plan.Children {
				if !containsPlanColumn(plan.Children[i].OutputColumns, currentName) {
					continue
				}
				if childIndex >= 0 {
					return nil, fmt.Errorf("ambiguous source column %q below plan node %s", currentName, plan.ID)
				}
				childIndex = i
			}
		}
		if childIndex < 0 {
			break
		}
		plan = plan.Children[childIndex]
	}
	return result, nil
}

func containsPlanColumn(columns []string, name string) bool {
	for _, column := range columns {
		if column == name {
			return true
		}
	}
	return false
}
