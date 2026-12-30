package semantic

import "fmt"

// CombineTableSchemas computes the union row schema for a statically known
// collection of tables. Missing fields become nullable/optional because
// rows from another input table may not carry those fields.
func CombineTableSchemas(tables []Type, columns []string) (Type, error) {
	if len(tables) == 0 { return Type{}, fmt.Errorf("Table.Combine requires at least one statically known table") }
	rows := make([]Type, len(tables))
	for index, table := range tables {
		row, err := tableRowRecord(table)
		if err != nil { return Type{}, fmt.Errorf("table %d: %w", index, err) }
		rows[index] = row
	}
	names := make([]string, 0)
	seen := make(map[string]struct{})
	if columns != nil {
		for _, name := range columns {
			if name == "" { return Type{}, fmt.Errorf("Table.Combine column name must not be empty") }
			if _, exists := seen[name]; exists { return Type{}, fmt.Errorf("Table.Combine column %q is repeated", name) }
			seen[name] = struct{}{}
			names = append(names, name)
		}
	} else {
		for _, row := range rows {
			for _, field := range row.Fields {
				if _, exists := seen[field.Name]; exists { continue }
				seen[field.Name] = struct{}{}
				names = append(names, field.Name)
			}
		}
	}
	result := Type{Kind:TypeRecord}
	for _, name := range names {
		var fieldType Type
		found, missing := false, false
		for _, row := range rows {
			field, exists := findTypeField(row.Fields, name)
			if !exists { missing = true; continue }
			if !found { fieldType = cloneType(field.Type); found = true } else { fieldType = commonTableColumnType(fieldType, field.Type) }
		}
		if !found { fieldType = AnyType() }
		if missing { fieldType = NullableType(fieldType) }
		result.Fields = append(result.Fields, TypeField{Name:name, Type:fieldType, Optional:missing})
	}
	for _, row := range rows { result.Open = result.Open || row.Open }
	return Type{Kind:TypeTable, Row:typePointer(result)}, nil
}

func commonTableColumnType(left, right Type) Type {
	if left.String() == right.String() { return cloneType(left) }
	if left.Kind == TypeAny || right.Kind == TypeAny || left.Kind == TypeUnknown || right.Kind == TypeUnknown { return AnyType() }
	if left.Kind == TypeNullable && left.Item != nil {
		return NullableType(commonTableColumnType(*left.Item, right))
	}
	if right.Kind == TypeNullable && right.Item != nil {
		return NullableType(commonTableColumnType(left, *right.Item))
	}
	return AnyType()
}
