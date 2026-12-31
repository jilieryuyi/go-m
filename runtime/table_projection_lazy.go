package runtime

import "fmt"

// resolveLazyTableFieldLineage follows only schema-preserving Project and
// Rename nodes. Filter, Window, Distinct, and other operators are barriers:
// callers must retain those nodes so predicate and row-order semantics do not
// change when a projection is pushed down.
func resolveLazyTableFieldLineage(table *Table, fieldName string) (*Table, string, error) {
	current := table
	name := fieldName
	for current != nil {
		if current.projectionSource != nil {
			index := tableColumnIndex(current.columns, name)
			if index < 0 || index >= len(current.projectionNames) {
				return nil, "", fmt.Errorf("unknown projected column %q", name)
			}
			name = current.projectionNames[index]
			current = current.projectionSource
			continue
		}
		if current.renameSource != nil {
			if original, found := current.renameNames[name]; found {
				name = original
			}
			current = current.renameSource
			continue
		}
		break
	}
	if current == nil {
		return nil, "", fmt.Errorf("cannot resolve field %q through nil table", fieldName)
	}
	return current, name, nil
}

// projectLazyRecord remaps a selected set of lazy record fields without
// forcing their thunks. It is shared by ordinary and fused projection paths.
func tableOptionalFieldFlags(columns []TableColumn) []bool {
	optionalFields := make([]bool, len(columns))
	for index, column := range columns {
		optionalFields[index] = column.Optional
	}
	return optionalFields
}

func projectLazyRecord(row Value, sourceNames, outputNames []string, optionalFields []bool) (Value, error) {
	if row.lazyFields != nil {
		fields := make([]LazyRecordField, 0, len(sourceNames))
		for i, sourceName := range sourceNames {
			index, found := row.lazyRecordIndex[sourceName]
			if !found && row.lazyRecordIndex == nil {
				for candidate, field := range row.lazyFields {
					if field.Name == sourceName {
						index, found = candidate, true
						break
					}
				}
			}
			if !found {
				if i < len(optionalFields) && optionalFields[i] {
					continue
				}
				return Value{}, fmt.Errorf("projected row is missing column %q", sourceName)
			}
			outputName := sourceName
			if i < len(outputNames) {
				outputName = outputNames[i]
			}
			fields = append(fields, LazyRecordField{Name: outputName, Thunk: row.lazyFields[index].Thunk})
		}
		return lazyRecordValue(fields), nil
	}
	fields := make([]RecordField, 0, len(sourceNames))
	for i, sourceName := range sourceNames {
		value, found := row.Field(sourceName)
		if !found {
			if i < len(optionalFields) && optionalFields[i] {
				continue
			}
			return Value{}, fmt.Errorf("projected row is missing column %q", sourceName)
		}
		outputName := sourceName
		if i < len(outputNames) {
			outputName = outputNames[i]
		}
		fields = append(fields, RecordField{Name: outputName, Value: value})
	}
	return RecordValue(fields...)
}

// SelectColumnsLazy projects columns in the requested order without
// materializing the source. Projection preserves the selected column metadata.
func (t *Table) SelectColumnsLazy(names []string) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if len(names) == 0 && len(t.columns) > 0 {
		return nil, fmt.Errorf("cannot select zero columns from a non-empty table")
	}
	// Build one schema index for the whole projection. Repeated linear
	// scans made wide, sparse projections O(schema × selected-columns).
	// A single index keeps validation and metadata lookup linear in the
	// input schema plus the requested output width.
	schemaIndexes := make(map[string]int, len(t.columns))
	for index, column := range t.columns {
		schemaIndexes[column.Name] = index
	}
	columns := make([]TableColumn, len(names))
	seen := make(map[string]struct{}, len(names))
	for i, name := range names {
		index, found := schemaIndexes[name]
		if !found {
			return nil, fmt.Errorf("unknown column %q", name)
		}
		if _, exists := seen[name]; exists {
			return nil, fmt.Errorf("duplicate selected column %q", name)
		}
		seen[name] = struct{}{}
		columns[i] = t.columns[index]
	}

	// Resolve each selected output field through the composable Project /
	// Rename lineage. Non-schema operators remain barriers.
	source := t
	sourceNames := make([]string, len(names))
	for i, name := range names {
		resolvedSource, physicalName, resolveErr := resolveLazyTableFieldLineage(t, name)
		if resolveErr != nil {
			return nil, resolveErr
		}
		if i == 0 {
			source = resolvedSource
		} else if source != resolvedSource {
			return nil, fmt.Errorf("projection fields resolve to different source tables")
		}
		sourceNames[i] = physicalName
	}
	optionalFields := make([]bool, len(columns))
	for index := range columns {
		optionalFields[index] = columns[index].Optional
	}
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		if source.filterSource != nil {
			inner, err := source.filterSource.Iterate()
			if err != nil {
				return nil, err
			}
			return &filterProjectTableIterator{
				inner:          inner,
				predicates:     append([]Value(nil), source.filterPredicates...),
				indexes:        make([]int, len(source.filterPredicates)),
				names:          append([]string(nil), sourceNames...),
				outputNames:    append([]string(nil), names...),
				optionalFields: tableOptionalFieldFlags(columns),
			}, nil
		}
		inner, err := source.Iterate()
		if err != nil {
			return nil, err
		}
		return &transformTableIterator{
			inner:                        inner,
			label:                        "Table.SelectColumns",
			preserveSparseOptionalFields: tableIteratorPreservesSparseOptionalFields(inner),
			transform: func(row Value, ctx *EvaluationContext) (Value, error) {
				return projectLazyRecord(row, sourceNames, names, optionalFields)
			},
		}, nil
	})
	if err != nil {
		return nil, err
	}
	result.projectionSource = source
	result.projectionNames = append([]string(nil), sourceNames...)
	// Keep the projection as a first-class Project node. The context-aware
	// eager-compatible API applies its own SelectColumns label at that boundary.
	sourceOperation := source.planNode().Operation
	lineageByOutput := make(map[string]ColumnLineage, len(t.columnLineage))
	for _, item := range t.columnLineage {
		lineageByOutput[item.OutputName] = item
	}
	result.columnLineage = make([]ColumnLineage, len(names))
	for i, name := range names {
		item, exists := lineageByOutput[name]
		// Column lineage is maintained in schema order throughout the table
		// operators. Fall back to that stable positional contract when older
		// producers leave OutputName blank or stale; otherwise a projection
		// would silently replace rich multi-source metadata with a direct edge.
		if !exists {
			if sourceIndex, found := schemaIndexes[name]; found &&
				sourceIndex < len(t.columnLineage) && len(t.columnLineage) == len(t.columns) {
				item, exists = t.columnLineage[sourceIndex], true
			}
		}
		if exists {
			// SourceName and SourcePath describe the original lineage edge.
			// sourceNames is only the physical field used by the lazy reader;
			// overwriting SourceName here loses aliases and nested source names.
			item.OutputName = name
			result.columnLineage[i] = item
		} else {
			result.columnLineage[i] = directColumnLineage(name, sourceNames[i], sourceOperation)
		}
	}
	result.columnLineage = cloneColumnLineage(result.columnLineage)
	return result, nil
}

// RemoveColumnsLazy drops columns while preserving source row order.
func (t *Table) RemoveColumnsLazy(names []string) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	remove := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" {
			return nil, fmt.Errorf("column name must not be empty")
		}
		if _, exists := remove[name]; exists {
			return nil, fmt.Errorf("duplicate column %q", name)
		}
		if tableColumnIndex(t.columns, name) < 0 {
			return nil, fmt.Errorf("unknown column %q", name)
		}
		remove[name] = struct{}{}
	}
	remaining := make([]string, 0, len(t.columns)-len(remove))
	for _, column := range t.columns {
		if _, drop := remove[column.Name]; !drop {
			remaining = append(remaining, column.Name)
		}
	}
	if len(remaining) == 0 && len(t.columns) > 0 {
		return nil, fmt.Errorf("cannot remove every column from a non-empty table")
	}
	return t.SelectColumnsLazy(remaining)
}

// RenameColumnsLazy renames schema fields as rows are consumed.
func (t *Table) RenameColumnsLazy(renames [][2]string) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	columns := t.Columns()
	renameMap := make(map[string]string, len(renames))
	seenSources := make(map[string]struct{}, len(renames))
	targets := make(map[string]struct{}, len(columns))
	for _, column := range columns {
		targets[column.Name] = struct{}{}
	}
	for _, pair := range renames {
		oldName, newName := pair[0], pair[1]
		if oldName == "" || newName == "" {
			return nil, fmt.Errorf("column names must not be empty")
		}
		if _, exists := seenSources[oldName]; exists {
			return nil, fmt.Errorf("duplicate rename source %q", oldName)
		}
		seenSources[oldName] = struct{}{}
		if _, exists := targets[oldName]; !exists {
			return nil, fmt.Errorf("unknown rename source %q", oldName)
		}
	}
	for _, pair := range renames {
		delete(targets, pair[0])
		renameMap[pair[0]] = pair[1]
	}
	for _, pair := range renames {
		if _, exists := targets[pair[1]]; exists {
			return nil, fmt.Errorf("rename target %q already exists", pair[1])
		}
		targets[pair[1]] = struct{}{}
	}
	for i := range columns {
		if replacement, ok := renameMap[columns[i].Name]; ok {
			columns[i].Name = replacement
		}
	}

	// Resolve the complete output schema to the nearest non-rename source.
	// This composes adjacent Rename operations into one row transformation,
	// and also keeps projections/filters as explicit semantic boundaries.
	renameSource := t
	outputToSource := make(map[string]string, len(columns))
	for _, column := range t.columns {
		outputName := column.Name
		if renamed, ok := renameMap[column.Name]; ok {
			outputName = renamed
		}
		resolvedSource, physicalName, resolveErr := resolveLazyTableFieldLineage(t, column.Name)
		if resolveErr != nil {
			return nil, resolveErr
		}
		if renameSource == t {
			renameSource = resolvedSource
		} else if renameSource != resolvedSource {
			return nil, fmt.Errorf("rename fields resolve to different source tables")
		}
		outputToSource[outputName] = physicalName
	}
	if renameSource == nil {
		return nil, fmt.Errorf("cannot resolve rename source")
	}

	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, err := renameSource.Iterate()
		if err != nil {
			return nil, err
		}
		return &transformTableIterator{
			inner:                        inner,
			label:                        "Table.RenameColumns",
			preserveSparseOptionalFields: tableIteratorPreservesSparseOptionalFields(inner),
			transform: func(row Value, ctx *EvaluationContext) (Value, error) {
				if row.lazyFields != nil {
					fields := make([]LazyRecordField, 0, len(columns))
					for _, column := range columns {
						sourceName := outputToSource[column.Name]
						index, exists := row.lazyRecordIndex[sourceName]
						if !exists && row.lazyRecordIndex == nil {
							for candidate, field := range row.lazyFields {
								if field.Name == sourceName {
									index, exists = candidate, true
									break
								}
							}
						}
						if !exists {
							if column.Optional {
								continue
							}
							return Value{}, fmt.Errorf("renamed row is missing column %q", sourceName)
						}
						fields = append(fields, LazyRecordField{Name: column.Name, Thunk: row.lazyFields[index].Thunk})
					}
					return lazyRecordValue(fields), nil
				}
				fields := make([]RecordField, 0, len(columns))
				for _, column := range columns {
					sourceName := outputToSource[column.Name]
					value, found, fieldErr := row.FieldWithContext(sourceName, ctx)
					if fieldErr != nil {
						return Value{}, fieldErr
					}
					if !found {
						if column.Optional {
							continue
						}
						return Value{}, fmt.Errorf("renamed row is missing column %q", sourceName)
					}
					fields = append(fields, RecordField{Name: column.Name, Value: value})
				}
				return RecordValue(fields...)
			},
		}, nil
	})
	if err != nil {
		return nil, err
	}
	result.renameSource = renameSource
	result.renameNames = make(map[string]string, len(columns))
	sourceOperation := renameSource.planNode().Operation
	lineageByOutput := make(map[string]ColumnLineage, len(t.columnLineage))
	for _, item := range t.columnLineage {
		lineageByOutput[item.OutputName] = item
	}
	result.columnLineage = make([]ColumnLineage, len(columns))
	for i, column := range columns {
		sourceName := outputToSource[column.Name]
		result.renameNames[column.Name] = sourceName
		originalName := column.Name
		for oldName, newName := range renameMap {
			if newName == column.Name {
				originalName = oldName
				break
			}
		}
		item, exists := lineageByOutput[originalName]
		if !exists && i < len(t.columnLineage) && len(t.columnLineage) == len(t.columns) {
			item, exists = t.columnLineage[i], true
		}
		if exists {
			item.OutputName = column.Name
			item.SourceName = sourceName
			result.columnLineage[i] = item
		} else {
			result.columnLineage[i] = directColumnLineage(column.Name, sourceName, sourceOperation)
		}
	}
	result.columnLineage = cloneColumnLineage(result.columnLineage)
	result.planOperation = "RenameColumns"
	result.planDetails = fmt.Sprintf("renames=%v", renames)
	result.planSourceNodes = []TablePlanNode{t.Plan()}
	return result, nil
}
