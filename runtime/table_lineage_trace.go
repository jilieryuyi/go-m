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
	// A copied multi-input dependency names inputs of the plan the copying
	// operator wrapped, so it cannot be validated against the wrapper's own
	// children. Follow the child that still carries the dependency instead.
	// The flag stays interior to one loop iteration: the hop ends the moment
	// the dependency is resolved, so the next node is read with its own
	// explicit source-input metadata.
	hopIndex := -1
	// Each entry is reported under the column the operator actually reads, so
	// a hop that lands on a renaming operator reports the renamed-from column
	// rather than repeating the alias the parent already recorded.
	step := 0
	for {
		copiedDependency := false
		hopIndex = -1
		rootStep := step == 0
		step++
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
			entry := *mapping
			if !rootStep && entry.SourceName != "" {
				entry.OutputName = entry.SourceName
			}
			result = append(result, entry)
			explicitDependency := false
			if len(mapping.Sources) > 0 {
				if len(plan.Children) == 0 { return nil, fmt.Errorf("multi-input dependencies for column %q have no source plan", currentName) }
				resolves := true
				for _, source := range mapping.Sources {
					if source.InputIndex >= 0 && source.InputIndex < len(plan.Children) && containsPlanColumn(plan.Children[source.InputIndex].OutputColumns, source.ColumnName) { continue }
					resolves = false
				}
				if resolves {
					if len(mapping.Sources) != 1 { explicitDependency = true; break }
					// A single-source dependency is one hop, so an operator
					// stacked on top of the join still reports its own mapping
					// instead of folding it into the copied one.
					hopIndex = mapping.Sources[0].InputIndex
					currentName = mapping.Sources[0].ColumnName
				} else {
					// The dependency was copied from the plan this operator
					// wrapped, so follow the child column that carries the same
					// provenance instead of the recorded input index.
					copiedDependency = true
					if aliasIndex, aliasColumn, ok := lineageAliasInput(plan, *mapping); ok {
						hopIndex = aliasIndex
						currentName = aliasColumn
					} else if len(mapping.Sources) == 1 {
						hopIndex = mapping.Sources[0].InputIndex
						currentName = mapping.Sources[0].ColumnName
					} else {
						break
					}
				}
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
			if hopIndex < 0 && !explicitDependency { currentName = mapping.SourceName }
		}

		if len(plan.Children) == 0 {
			break
		}
		childIndex := -1
		if mapping != nil && !copiedDependency {
			if hopIndex >= 0 { childIndex = hopIndex }
		}
		if mapping != nil && !copiedDependency && hopIndex < 0 {
			// Explicit source-input metadata resolves multi-input operators
			// without guessing from duplicate column names.
			childIndex = mapping.SourceInputIndex
			if childIndex < 0 || childIndex >= len(plan.Children) {
				return nil, fmt.Errorf("invalid source input %d for column %q at plan node %s", childIndex, currentName, plan.ID)
			}
			if !containsPlanColumn(plan.Children[childIndex].OutputColumns, currentName) {
				return nil, fmt.Errorf("source column %q is absent from input %d at plan node %s", currentName, childIndex, plan.ID)
			}
		} else if mapping == nil || copiedDependency {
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
