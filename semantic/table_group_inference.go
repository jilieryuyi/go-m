package semantic

import "fmt"

type TableGroupColumn struct {
	Name string
	Type Type
}

// GroupTableSchema retains the selected key fields and appends aggregation
// outputs. Aggregation result types may remain unknown when no safe static
// result annotation or callback return type is available.
func GroupTableSchema(source Type, keys []string, aggregations []TableGroupColumn) (Type, error) {
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	if len(keys) == 0 { return Type{}, fmt.Errorf("Table.Group requires at least one key column") }
	result := Type{Kind:TypeRecord}
	seen := make(map[string]struct{}, len(keys)+len(aggregations))
	for _, name := range keys {
		if _, duplicate := seen[name]; duplicate { return Type{}, fmt.Errorf("Table.Group key %q is repeated", name) }
		field, exists := findTypeField(row.Fields, name)
		if !exists { return Type{}, fmt.Errorf("Table.Group key column %q does not exist", name) }
		seen[name] = struct{}{}
		result.Fields = append(result.Fields, cloneTypeField(field))
	}
	for _, aggregation := range aggregations {
		if aggregation.Name == "" { return Type{}, fmt.Errorf("Table.Group aggregation name must not be empty") }
		if _, duplicate := seen[aggregation.Name]; duplicate { return Type{}, fmt.Errorf("Table.Group output column %q conflicts with an existing output", aggregation.Name) }
		seen[aggregation.Name] = struct{}{}
		result.Fields = append(result.Fields, TypeField{Name:aggregation.Name, Type:cloneType(aggregation.Type)})
	}
	result.Open = row.Open
	return Type{Kind:TypeTable, Row:typePointer(result)}, nil
}
