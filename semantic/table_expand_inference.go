package semantic

import (
	"fmt"
	"github.com/jilieryuyi/go-m/ast"
)

// ExpandTableListColumn models the row-shape effect of expanding a list-valued
// column: the column remains present, but its element type becomes the field type.
func ExpandTableListColumn(source Type, column string) (Type, error) {
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	result := cloneType(row)
	field, exists := findTypeField(result.Fields, column)
	if !exists { return Type{}, fmt.Errorf("table schema has no column %q", column) }
	if field.Type.Kind != TypeList || field.Type.Item == nil {
		return Type{}, fmt.Errorf("column %q is not a list with a known element type", column)
	}
	for index := range result.Fields {
		if result.Fields[index].Name == column {
			result.Fields[index].Type = cloneType(*field.Type.Item)
			break
		}
	}
	return Type{Kind:TypeTable, Row:typePointer(result)}, nil
}

// ExpandTableRecordColumn replaces a record-valued column with selected fields.
// Expanded fields occupy the original column's position and retain source order.
func ExpandTableRecordColumn(source Type, column string, fields, newNames []string) (Type, error) {
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	if len(fields) == 0 { return Type{}, fmt.Errorf("record expansion requires at least one field") }
	if len(newNames) != 0 && len(newNames) != len(fields) {
		return Type{}, fmt.Errorf("new column names count %d does not match expanded fields count %d", len(newNames), len(fields))
	}
	sourceField, exists := findTypeField(row.Fields, column)
	if !exists { return Type{}, fmt.Errorf("table schema has no column %q", column) }
	if sourceField.Type.Kind != TypeRecord {
		return Type{}, fmt.Errorf("column %q is not a record", column)
	}
	selected := make([]TypeField, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	for index, name := range fields {
		if _, duplicate := seen[name]; duplicate { return Type{}, fmt.Errorf("record field %q is expanded more than once", name) }
		seen[name] = struct{}{}
		field, ok := findTypeField(sourceField.Type.Fields, name)
		if !ok { return Type{}, fmt.Errorf("record column %q has no field %q", column, name) }
		newName := name
		if len(newNames) != 0 { newName = newNames[index] }
		if newName == "" { return Type{}, fmt.Errorf("expanded column name must not be empty") }
		selected = append(selected, TypeField{Name:newName, Type:cloneType(field.Type), Optional:field.Optional})
	}
	result := Type{Kind:TypeRecord, Open:row.Open}
	seenOutput := make(map[string]struct{}, len(row.Fields)+len(selected))
	for _, field := range row.Fields {
		if field.Name == column {
			for _, expanded := range selected {
				if _, duplicate := seenOutput[expanded.Name]; duplicate { return Type{}, fmt.Errorf("expanded schema contains duplicate column %q", expanded.Name) }
				seenOutput[expanded.Name] = struct{}{}
				result.Fields = append(result.Fields, cloneTypeField(expanded))
			}
			continue
		}
		if _, duplicate := seenOutput[field.Name]; duplicate { return Type{}, fmt.Errorf("expanded schema contains duplicate column %q", field.Name) }
		seenOutput[field.Name] = struct{}{}
		result.Fields = append(result.Fields, cloneTypeField(field))
	}
	return Type{Kind:TypeTable, Row:typePointer(result)}, nil
}

func staticOptionalTextList(argument *ast.Argument) ([]string, bool) {
	if argument == nil { return nil, true }
	return staticTextList(argument.Value)
}

func AddTableIndexColumnWithType(source Type, name string, columnType Type) (Type, error) {
	if columnType.Kind == TypeUnknown || columnType.Kind == TypeNull {
		return Type{}, fmt.Errorf("index column type must be known and non-null")
	}
	return AddTableColumn(source, name, columnType)
}
