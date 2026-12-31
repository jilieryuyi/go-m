package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// Pivot rotates attribute/value pairs into columns. The implementation is
// deliberately blocking: it must see all rows to assemble key groups and
// resolve duplicate cells.
func (t *Table) Pivot(context *EvaluationContext, pivotValues []Value, attributeColumn, valueColumn string, aggregation Value) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("Table.Pivot requires a table") }
	if context == nil { context = NewEvaluationContext() }
	workingSet := newTableWorkingSet(context)
	defer workingSet.Release()
	if attributeColumn == "" || valueColumn == "" || attributeColumn == valueColumn {
		return nil, fmt.Errorf("Table.Pivot attributeColumn and valueColumn must be non-empty and distinct")
	}
	attributeIndex := tableColumnIndex(t.columns, attributeColumn)
	valueIndex := tableColumnIndex(t.columns, valueColumn)
	if attributeIndex < 0 { return nil, fmt.Errorf("Table.Pivot attribute column %q does not exist", attributeColumn) }
	if valueIndex < 0 { return nil, fmt.Errorf("Table.Pivot value column %q does not exist", valueColumn) }

	// Reserve deterministic state for the requested output columns before
	// allocating the parallel name/index structures.
	if len(pivotValues) > int(^uint(0)>>1)/64 {
		return nil, fmt.Errorf("Table.Pivot pivotValues exceeds addressable resource limits")
	}
	if err := workingSet.Reserve(int64(len(pivotValues)) * 64); err != nil {
		return nil, fmt.Errorf("Table.Pivot pivotValues: %w", err)
	}
	pivotNames := make([]string, len(pivotValues))
	pivotSeen := make(map[string]struct{}, len(pivotValues))
	pivotIndexes := make(map[string]int, len(pivotValues))
	for i, value := range pivotValues {
		if err := context.HostContext().Err(); err != nil { return nil, err }
		name, ok := value.Text()
		if !ok || name == "" { return nil, fmt.Errorf("Table.Pivot pivotValues[%d] must be non-empty text", i) }
		if _, exists := pivotSeen[name]; exists { return nil, fmt.Errorf("Table.Pivot pivot value %q is duplicated", name) }
		pivotSeen[name] = struct{}{}
		pivotIndexes[name] = i
		pivotNames[i] = name
	}
	if aggregation.Kind() != KindNull && aggregation.Kind() != KindFunction {
		return nil, fmt.Errorf("Table.Pivot aggregationFunction must be a function or null: %w", ErrTypeMismatch)
	}

	keyColumns := make([]TableColumn, 0, len(t.columns)-2)
	for _, column := range t.columns {
		if err := context.HostContext().Err(); err != nil { return nil, err }
		if column.Name != attributeColumn && column.Name != valueColumn { keyColumns = append(keyColumns, column) }
	}
	for _, name := range pivotNames {
		if err := context.HostContext().Err(); err != nil { return nil, err }
		if tableColumnIndex(keyColumns, name) >= 0 {
			return nil, fmt.Errorf("Table.Pivot output column %q conflicts with an existing key column", name)
		}
	}
	outputColumns := cloneTableColumns(keyColumns)
	valueColumnSchema := t.columns[valueIndex]
	if aggregation.Kind() == KindFunction {
		// An arbitrary callback may change the cell type; without a declared
		// function return annotation, retaining the input type would be unsound.
		valueColumnSchema = TableColumn{TypeName: "any", Type: &semantic.Type{Kind: semantic.TypeAny}}
	}
	// Every pivot output field is present in every result row. A missing
	// key/attribute combination is represented by a null value, so express
	// nullability in the value type rather than weakening field presence with
	// Optional metadata.
	pivotType := semanticTypeFromName(valueColumnSchema.TypeName)
	if valueColumnSchema.Type != nil {
		pivotType = cloneType(*valueColumnSchema.Type)
	}
	if pivotType.Kind != semantic.TypeAny && pivotType.Kind != semantic.TypeNull && pivotType.Kind != semantic.TypeNullable {
		// Build the wrapper from a detached copy: assigning a literal whose Item
		// points at pivotType itself would make the type graph cyclic, and every
		// structural walk over the column schema would then never terminate.
		pivotType = semantic.NullableType(pivotType)
	}
	pivotTypeName := pivotType.String()
	for _, name := range pivotNames {
		pivotColumn := TableColumn{
			Name: name,
			TypeName: pivotTypeName,
			Type: &pivotType,
		}
		outputColumns = append(outputColumns, cloneTableColumns([]TableColumn{pivotColumn})[0])
	}

	source, sourceSnapshotReservation, err := t.materializeWithReservation(context, 0)
	if err != nil { return nil, fmt.Errorf("Table.Pivot source: %w", err) }
	defer sourceSnapshotReservation.Release()

	type pivotGroup struct {
		keys []Value
		cells [][]Value
	}
	groups := make([]pivotGroup, 0)
	// Hashable scalar keys use indexed lookup; composite/unhashable keys retain
	// the semantic-equality fallback without forcing all groups into O(n²).
	groupBuckets := make(map[string][]int)
	unhashableGroups := make([]int, 0)
	for rowIndex, row := range source.rows {
		if err := context.HostContext().Err(); err != nil { return nil, err }
		attribute, found, err := row.FieldWithContext(attributeColumn, context)
		if err != nil { return nil, err }
		if !found { return nil, fmt.Errorf("Table.Pivot row %d is missing attribute column %q", rowIndex, attributeColumn) }
		attributeName, ok := attribute.Text()
		if !ok { return nil, fmt.Errorf("Table.Pivot row %d attribute value must be text", rowIndex) }
		pivotIndex, pivotExists := pivotIndexes[attributeName]
		if !pivotExists {
			return nil, fmt.Errorf("Table.Pivot row %d has attribute %q not present in pivotValues", rowIndex, attributeName)
		}
		cell, found, err := row.FieldWithContext(valueColumn, context)
		if err != nil { return nil, err }
		if !found { return nil, fmt.Errorf("Table.Pivot row %d is missing value column %q", rowIndex, valueColumn) }

		keys := make([]Value, len(keyColumns))
		for i, column := range keyColumns {
			keys[i], found, err = row.FieldWithContext(column.Name, context)
			if err != nil { return nil, err }
			if !found { return nil, fmt.Errorf("Table.Pivot row %d is missing key column %q", rowIndex, column.Name) }
		}
		encoded, hashable, keyErr := tableValuesKey(keys)
		if keyErr != nil { return nil, keyErr }
		groupIndex := -1
		candidates := unhashableGroups
		if hashable { candidates = groupBuckets[encoded] }
		for _, candidate := range candidates {
			equal, compareErr := tableGroupKeysEqual(keys, groups[candidate].keys, Value{}, context)
			if compareErr != nil { return nil, compareErr }
			if equal { groupIndex = candidate; break }
		}
		if groupIndex < 0 {
			const maxInt64 = int64(^uint64(0) >> 1)
			keyCount, pivotCount := int64(len(keys)), int64(len(pivotNames))
			if keyCount > (maxInt64-96)/24 {
				return nil, fmt.Errorf("Table.Pivot group key allocation size overflow")
			}
			groupBytes := int64(96) + keyCount*24
			if pivotCount > (maxInt64-groupBytes)/24 {
				return nil, fmt.Errorf("Table.Pivot group cell allocation size overflow")
			}
			groupBytes += pivotCount*24
			if err := workingSet.Reserve(groupBytes); err != nil { return nil, err }
			cells := make([][]Value, len(pivotNames))
			groups = append(groups, pivotGroup{keys:keys, cells:cells})
			groupIndex = len(groups)-1
			if hashable { groupBuckets[encoded] = append(groupBuckets[encoded], groupIndex) } else { unhashableGroups = append(unhashableGroups, groupIndex) }
		}
		if err := workingSet.Reserve(24); err != nil { return nil, err }
		groups[groupIndex].cells[pivotIndex] = append(groups[groupIndex].cells[pivotIndex], cell)
	}

	resultRows := make([]Value, 0, len(groups))
	for groupIndex, group := range groups {
		if err := context.HostContext().Err(); err != nil { return nil, err }
		fields := make([]RecordField, 0, len(outputColumns))
		for i, column := range keyColumns { fields = append(fields, RecordField{Name:column.Name, Value:group.keys[i]}) }
		for i, name := range pivotNames {
			values := group.cells[i]
			value := NullValue()
			switch len(values) {
			case 0:
				// Missing attribute/key combinations are represented by null.
			case 1:
				value = values[0]
			default:
				if aggregation.Kind() != KindFunction {
					return nil, fmt.Errorf("Table.Pivot group %d has multiple values for attribute %q; provide aggregationFunction", groupIndex, name)
				}
				// The callback receives a fresh list container. Cell references
				// were already charged during grouping; charge this container
				// before allocating it or invoking user code.
				const maxInt64 = int64(^uint64(0) >> 1)
				if int64(len(values)) > (maxInt64-24)/8 {
					return nil, fmt.Errorf("Table.Pivot aggregation input exceeds addressable resource limits")
				}
				if err := workingSet.Reserve(24 + int64(len(values))*8); err != nil {
					return nil, fmt.Errorf("Table.Pivot aggregate group %d attribute %q: %w", groupIndex, name, err)
				}
				value, err = invokeHostFunctionWithScopedBudgetedArg(aggregation, ListValue(values...), context, "Table.Pivot aggregation")
				if err != nil { return nil, fmt.Errorf("Table.Pivot aggregate group %d attribute %q: %w", groupIndex, name, err) }
			}
			fields = append(fields, RecordField{Name:name, Value:value})
		}
		row, rowErr := RecordValue(fields...)
		if rowErr != nil { return nil, rowErr }
		resultRows = append(resultRows, row)
	}
	result, err := newTableWithContext(outputColumns, resultRows, context)
	if err != nil { return nil, err }
	result.planOperation = "Pivot"
	result.planDetails = fmt.Sprintf("attribute=%s, value=%s, pivotValues=%d, groups=%d", attributeColumn, valueColumn, len(pivotNames), len(groups))
	result.planSources = []*Table{t}
	sourceOperation := t.planNode().Operation
	for _, column := range keyColumns {
		result.columnLineage = append(result.columnLineage, directColumnLineage(column.Name, column.Name, sourceOperation))
	}
	// Each generated pivot field is selected by the attribute column and
	// populated from the value column. Keep both dependencies explicit,
	// including when an aggregation function combines duplicate cells.
	for _, name := range pivotNames {
		result.columnLineage = append(result.columnLineage, ColumnLineage{
			OutputName: name, SourceOperation: "Pivot",
			SourceColumns: []string{attributeColumn, valueColumn},
		})
	}
	return result, nil
}

func tablePivot(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 4 || len(args) > 5 { return Value{}, fmt.Errorf("Table.Pivot expects 4 or 5 arguments") }
	table, ok := args[0].Table()
	if !ok || table == nil { return Value{}, ErrTypeMismatch }
	pivotValues, err := args[1].ListWithContext(context)
	if err != nil { return Value{}, fmt.Errorf("Table.Pivot pivotValues: %w", err) }
	attribute, ok := args[2].Text()
	if !ok { return Value{}, fmt.Errorf("Table.Pivot attributeColumn must be text") }
	value, ok := args[3].Text()
	if !ok { return Value{}, fmt.Errorf("Table.Pivot valueColumn must be text") }
	aggregation := NullValue()
	if len(args) == 5 { aggregation = args[4] }
	result, err := table.Pivot(context, pivotValues, attribute, value, aggregation)
	if err != nil { return Value{}, err }
	return TableValue(result), nil
}
