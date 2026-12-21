package semantic

import "fmt"

func SelectTableColumnsWithMissingPolicy(source Type, columns []string, policy string) (Type, error) {
	ignore, useNull, err := ApplyMissingFieldPolicy(policy)
	if err != nil { return Type{}, err }
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	seen := make(map[string]struct{}, len(columns))
	result := Type{Kind:TypeRecord}
	for _, name := range columns {
		if _, duplicate := seen[name]; duplicate { return Type{}, fmt.Errorf("duplicate selected column %q", name) }
		seen[name] = struct{}{}
		field, exists := findTypeField(row.Fields, name)
		if exists { result.Fields = append(result.Fields, cloneTypeField(field)); continue }
		if ignore { continue }
		if useNull { result.Fields = append(result.Fields, TypeField{Name:name, Type:NullableType(AnyType())}); continue }
		return Type{}, fmt.Errorf("table schema has no column %q", name)
	}
	return Type{Kind:TypeTable, Row:typePointer(result)}, nil
}

func RemoveTableColumnsWithMissingPolicy(source Type, columns []string, policy string) (Type, error) {
	ignore, _, err := ApplyMissingFieldPolicy(policy)
	if err != nil { return Type{}, err }
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	remove := make(map[string]struct{}, len(columns))
	for _, name := range columns {
		if _, duplicate := remove[name]; duplicate { return Type{}, fmt.Errorf("duplicate removed column %q", name) }
		if _, exists := findTypeField(row.Fields, name); !exists && !ignore { return Type{}, fmt.Errorf("table schema has no column %q", name) }
		remove[name] = struct{}{}
	}
	result := Type{Kind:TypeRecord, Open:row.Open}
	for _, field := range row.Fields { if _, excluded := remove[field.Name]; !excluded { result.Fields = append(result.Fields, cloneTypeField(field)) } }
	return Type{Kind:TypeTable, Row:typePointer(result)}, nil
}

func RenameTableColumnsWithMissingPolicy(source Type, renames [][2]string, policy string) (Type, error) {
	ignore, _, err := ApplyMissingFieldPolicy(policy)
	if err != nil { return Type{}, err }
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	filtered := make([][2]string, 0, len(renames))
	for _, pair := range renames {
		if _, exists := findTypeField(row.Fields, pair[0]); !exists && ignore { continue }
		filtered = append(filtered, pair)
	}
	return RenameTableColumns(source, filtered)
}

func ReorderTableColumnsWithMissingPolicy(source Type, columns []string, policy string) (Type, error) {
	ignore, _, err := ApplyMissingFieldPolicy(policy)
	if err != nil { return Type{}, err }
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	filtered := make([]string, 0, len(columns))
	for _, name := range columns {
		if _, exists := findTypeField(row.Fields, name); !exists && ignore { continue }
		filtered = append(filtered, name)
	}
	return ReorderTableColumns(source, filtered)
}

func TransformTableColumnTypesWithMissingPolicy(source Type, changes []TableColumnTypeChange, policy string) (Type, error) {
	ignore, useNull, err := ApplyMissingFieldPolicy(policy)
	if err != nil { return Type{}, err }
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	filtered := make([]TableColumnTypeChange, 0, len(changes))
	missing := make([]TableColumnTypeChange, 0)
	for _, change := range changes {
		if _, exists := findTypeField(row.Fields, change.Name); exists {
			filtered = append(filtered, change)
			continue
		}
		if ignore { continue }
		if useNull { missing = append(missing, change); continue }
		return Type{}, fmt.Errorf("table schema has no column %q", change.Name)
	}
	result, err := TransformTableColumnTypes(source, filtered)
	if err != nil { return Type{}, err }
	if len(missing) == 0 { return result, nil }
	updated := cloneType(*result.Row)
	for _, change := range missing {
		if change.Type.Kind == TypeUnknown { return Type{}, fmt.Errorf("column %q has unknown target type", change.Name) }
		updated.Fields = append(updated.Fields, TypeField{Name:change.Name, Type:NullableType(change.Type)})
	}
	return Type{Kind:TypeTable, Row:typePointer(updated)}, nil
}


// TransformTableColumnSchemasWithMissingPolicy applies static transforms while
// honoring the M MissingField policy for columns absent from the source schema.
func TransformTableColumnSchemasWithMissingPolicy(source Type, transforms []TableColumnTransform, policy string) (Type, error) {
	ignore, useNull, err := ApplyMissingFieldPolicy(policy)
	if err != nil { return Type{}, err }
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	filtered := make([]TableColumnTransform, 0, len(transforms))
	missing := make([]TableColumnTransform, 0)
	seen := make(map[string]struct{}, len(transforms))
	for _, transform := range transforms {
		if _, duplicate := seen[transform.Name]; duplicate {
			return Type{}, fmt.Errorf("column %q is transformed more than once", transform.Name)
		}
		seen[transform.Name] = struct{}{}
		if _, exists := findTypeField(row.Fields, transform.Name); exists {
			filtered = append(filtered, transform)
			continue
		}
		if ignore { continue }
		if useNull { missing = append(missing, transform); continue }
		return Type{}, fmt.Errorf("table schema has no column %q", transform.Name)
	}
	result, err := TransformTableColumnSchemas(source, filtered)
	if err != nil { return Type{}, err }
	if len(missing) == 0 { return result, nil }
	updated := cloneType(*result.Row)
	for _, transform := range missing {
		updated.Fields = append(updated.Fields, TypeField{Name: transform.Name, Type: NullableType(transform.Type)})
	}
	return Type{Kind: TypeTable, Row: typePointer(updated)}, nil
}
