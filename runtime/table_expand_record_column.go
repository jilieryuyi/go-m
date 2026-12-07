package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// tableExpandRecordColumn replaces one record-valued column with the selected
// record fields. The source remains lazy; null records expand to null cells.
func tableExpandRecordColumn(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 3 || len(args) > 4 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ExpandRecordColumn: %w", ErrTypeMismatch)
	}
	table, _ := args[0].Table()
	columnName, ok := args[1].Text()
	if !ok || columnName == "" {
		return Value{}, fmt.Errorf("Table.ExpandRecordColumn column must be non-empty text")
	}
	fields, err := textListOrSingle(args[2], ctx)
	if err != nil { return Value{}, fmt.Errorf("Table.ExpandRecordColumn fieldNames: %w", err) }
	if len(fields) == 0 { return Value{}, fmt.Errorf("Table.ExpandRecordColumn requires at least one field") }
	newNames := append([]string(nil), fields...)
	if len(args) == 4 && args[3].Kind() != KindNull {
		newNames, err = textListOrSingle(args[3], ctx)
		if err != nil { return Value{}, fmt.Errorf("Table.ExpandRecordColumn newColumnNames: %w", err) }
		if len(newNames) != len(fields) {
			return Value{}, fmt.Errorf("Table.ExpandRecordColumn newColumnNames length %d does not match fieldNames length %d", len(newNames), len(fields))
		}
	}
	sourceIndex := -1
	for i, column := range table.columns {
		if column.Name == columnName { sourceIndex = i; break }
	}
	if sourceIndex < 0 { return Value{}, fmt.Errorf("Table.ExpandRecordColumn: column %q not found", columnName) }
	seenFields := make(map[string]struct{}, len(fields))
	optionalFields := make(map[string]bool, len(fields))
	optionalNonNullableFields := make(map[string]bool, len(fields))
	for _, name := range fields {
		if name == "" { return Value{}, fmt.Errorf("Table.ExpandRecordColumn field name must not be empty") }
		if _, duplicate := seenFields[name]; duplicate { return Value{}, fmt.Errorf("Table.ExpandRecordColumn duplicate field %q", name) }
		seenFields[name] = struct{}{}
	}
	if declared := table.columns[sourceIndex].Type; declared != nil {
		recordType := cloneType(*declared)
		if recordType.Kind == semantic.TypeNullable && recordType.Item != nil { recordType = *recordType.Item }
		if recordType.Kind == semantic.TypeRecord {
			for _, field := range recordType.Fields {
				if _, selected := seenFields[field.Name]; selected {
					optionalFields[field.Name] = field.Optional
					optionalNonNullableFields[field.Name] = field.Optional && field.Type.Kind != semantic.TypeNullable
				}
			}
		}
	}
	outputColumns := make([]TableColumn, 0, len(table.columns)-1+len(newNames))
	outputNames := make([]string, 0, cap(outputColumns))
	seenOutput := make(map[string]struct{}, cap(outputColumns))
	appendColumn := func(column TableColumn) error {
		if column.Name == "" { return fmt.Errorf("Table.ExpandRecordColumn output name must not be empty") }
		if _, duplicate := seenOutput[column.Name]; duplicate { return fmt.Errorf("Table.ExpandRecordColumn output column %q is duplicated", column.Name) }
		seenOutput[column.Name] = struct{}{}
		outputColumns = append(outputColumns, column)
		outputNames = append(outputNames, column.Name)
		return nil
	}
	for i, column := range table.columns {
		if i != sourceIndex {
			if err := appendColumn(column); err != nil { return Value{}, err }
			continue
		}
		for i, name := range newNames {
			column := TableColumn{Name:name, TypeName:"any", Type:typePointer(semantic.AnyType())}
			if table.columns[sourceIndex].Type != nil {
				recordType := cloneType(*table.columns[sourceIndex].Type)
				// A nullable outer record makes every expanded cell nullable,
				// independently of the nested field's own nullability.
				outerNullable := recordType.Kind == semantic.TypeNullable
				if outerNullable && recordType.Item != nil { recordType = *recordType.Item }
				if recordType.Kind == semantic.TypeRecord {
					for _, field := range recordType.Fields {
						if field.Name != fields[i] { continue }
						fieldType := cloneType(field.Type)
						if outerNullable && fieldType.Kind != semantic.TypeNullable {
							fieldType = semantic.Type{Kind:semantic.TypeNullable, Item:typePointer(fieldType)}
						}
						column.Type = typePointer(fieldType)
						column.TypeName = fieldType.String()
						column.Optional = field.Optional
						break
					}
				}
			}
			if err := appendColumn(column); err != nil { return Value{}, err }
		}
	}
	result, err := NewLazyTable(outputColumns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate()
		if openErr != nil { return nil, openErr }
		return &transformTableIterator{
			inner: inner,
			label: "Table.ExpandRecordColumn",
			transform: func(row Value, rowContext *EvaluationContext) (Value, error) {
				workingSet := newTableWorkingSet(rowContext)
				// Install cleanup before the first reservation: every later
				// reservation can fail independently.
				defer workingSet.Release()
				if reserveErr := workingSet.Reserve(48); reserveErr != nil {
					return Value{}, fmt.Errorf("Table.ExpandRecordColumn working set: %w", reserveErr)
				}
				if reserveErr := workingSet.ReserveItems(len(table.columns), 24); reserveErr != nil {
					return Value{}, fmt.Errorf("Table.ExpandRecordColumn outer fields: %w", reserveErr)
				}
				if reserveErr := workingSet.ReserveItems(len(fields), 24); reserveErr != nil {
					return Value{}, fmt.Errorf("Table.ExpandRecordColumn expanded fields: %w", reserveErr)
				}
				// The final RecordValue field slice coexists with both the
				// detached outer fields and the selected expanded values.
				// Optional expanded fields may be omitted, so reserving the
				// planned output width is a safe upper bound.
				if reserveErr := workingSet.ReserveItems(len(outputNames), 24); reserveErr != nil {
					return Value{}, fmt.Errorf("Table.ExpandRecordColumn output fields: %w", reserveErr)
				}
				source, found, fieldErr := row.FieldWithContext(columnName, rowContext)
				if fieldErr != nil { return Value{}, fieldErr }
				if cancelErr := rowContext.HostContext().Err(); cancelErr != nil { return Value{}, cancelErr }
				if !found { return Value{}, fmt.Errorf("source row is missing column %q", columnName) }
				expanded := make([]Value, len(fields))
				expandedPresent := make([]bool, len(fields))
				if source.Kind() == KindNull {
					for i := range expanded { expanded[i] = NullValue(); expandedPresent[i] = true }
				} else {
					if source.Kind() != KindRecord { return Value{}, fmt.Errorf("column %q must contain records or null", columnName) }
					for i, field := range fields {
						value, exists, valueErr := source.FieldWithContext(field, rowContext)
						if valueErr != nil { return Value{}, valueErr }
						if cancelErr := rowContext.HostContext().Err(); cancelErr != nil { return Value{}, cancelErr }
						if !exists {
							if !optionalFields[field] { return Value{}, fmt.Errorf("record column %q is missing field %q", columnName, field) }
							continue
						}
						if optionalNonNullableFields[field] && value.Kind() == KindNull {
							// The source table boundary normalizes an absent
							// Optional field to null. A non-nullable optional
							// field cannot contain an explicit null (validated
							// upstream), so preserve absence on expansion.
							continue
						}
						expanded[i] = value
						expandedPresent[i] = true
					}
				}
				out := make([]RecordField, 0, len(outputNames))
				for i, sourceColumn := range table.columns {
					if i == sourceIndex {
						for j, newName := range newNames {
							if !expandedPresent[j] { continue }
							out = append(out, RecordField{Name:newName, Value:expanded[j]})
						}
						continue
					}
					value, exists, valueErr := row.FieldWithContext(sourceColumn.Name, rowContext)
					if valueErr != nil { return Value{}, valueErr }
					if cancelErr := rowContext.HostContext().Err(); cancelErr != nil { return Value{}, cancelErr }
					if !exists { return Value{}, fmt.Errorf("source row is missing column %q", sourceColumn.Name) }
					out = append(out, RecordField{Name:sourceColumn.Name, Value:value})
				}
				result, resultErr := RecordValue(out...)
				if resultErr != nil { return Value{}, resultErr }
				// Do not publish a fully assembled row into the generic
				// transform iterator after its host context was canceled.
				// Returning a transient error keeps the source row pending;
				// a later Next can retry without advancing the source.
				if cancelErr := rowContext.HostContext().Err(); cancelErr != nil {
					return Value{}, cancelErr
				}
				return result, nil
			},
		}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "ExpandRecordColumn"
	result.planDetails = fmt.Sprintf("column=%s fields=%v", columnName, fields)
	result.planSources = []*Table{table}
	for _, sourceColumn := range table.columns {
		if sourceColumn.Name == columnName { continue }
		result.columnLineage = append(result.columnLineage, ColumnLineage{
			OutputName: sourceColumn.Name, SourceName: sourceColumn.Name, SourceOperation: "ExpandRecordColumn",
		})
	}
	for i, outputName := range newNames {
		result.columnLineage = append(result.columnLineage, ColumnLineage{
			OutputName: outputName, SourceName: columnName,
			SourceOperation: "ExpandRecordColumn", SourcePath: []string{fields[i]},
		})
	}
	return TableValue(result), nil
}
