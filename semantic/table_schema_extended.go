package semantic

import (
	"fmt"

	"github.com/jilieryuyi/go-m/ast"
)

// ReorderTableColumns moves the requested known columns to the front in the
// supplied order; unmentioned columns retain their relative order.
func ReorderTableColumns(source Type, columns []string) (Type, error) {
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	seen := make(map[string]struct{}, len(columns))
	ordered := Type{Kind:TypeRecord, Open:row.Open}
	for _, name := range columns {
		if _, duplicate := seen[name]; duplicate { return Type{}, fmt.Errorf("duplicate reordered column %q", name) }
		seen[name] = struct{}{}
		field, ok := findTypeField(row.Fields, name)
		if !ok { return Type{}, fmt.Errorf("table schema has no column %q", name) }
		ordered.Fields = append(ordered.Fields, cloneTypeField(field))
	}
	for _, field := range row.Fields {
		if _, already := seen[field.Name]; !already { ordered.Fields = append(ordered.Fields, cloneTypeField(field)) }
	}
	return Type{Kind:TypeTable, Row:typePointer(ordered)}, nil
}

// TransformTableColumnTypes changes the declared types of named existing
// columns while preserving order, optionality, and row openness.
func TransformTableColumnTypes(source Type, changes []TableColumnTypeChange) (Type, error) {
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	updates := make(map[string]Type, len(changes))
	for _, change := range changes {
		if _, duplicate := updates[change.Name]; duplicate { return Type{}, fmt.Errorf("column %q has more than one type transformation", change.Name) }
		if _, exists := findTypeField(row.Fields, change.Name); !exists { return Type{}, fmt.Errorf("table schema has no column %q", change.Name) }
		if change.Type.Kind == TypeUnknown { return Type{}, fmt.Errorf("column %q has unknown target type", change.Name) }
		updates[change.Name] = cloneType(change.Type)
	}
	result := Type{Kind:TypeRecord, Open:row.Open}
	for _, field := range row.Fields {
		if target, ok := updates[field.Name]; ok { field.Type = target }
		result.Fields = append(result.Fields, cloneTypeField(field))
	}
	return Type{Kind:TypeTable, Row:typePointer(result)}, nil
}

type TableColumnTypeChange struct { Name string; Type Type }

// AddTableIndexColumn appends a required numeric index column.
func AddTableIndexColumn(source Type, name string) (Type, error) {
	return AddTableColumn(source, name, primitive("number"))
}

// ApplyMissingFieldPolicy applies the supported static M MissingField behavior
// to schema operations. Empty policy means the default error behavior.
func ApplyMissingFieldPolicy(policy string) (ignore, useNull bool, err error) {
	switch policy {
	case "", "MissingField.Error": return false, false, nil
	case "MissingField.Ignore": return true, false, nil
	case "MissingField.UseNull": return false, true, nil
	default: return false, false, fmt.Errorf("unsupported MissingField policy %q", policy)
	}
}

func staticTypeChanges(expression ast.Expr) ([]TableColumnTypeChange, bool) {
	items, ok := staticListItems(expression)
	if !ok { return nil, false }
	changes := make([]TableColumnTypeChange, 0, len(items))
	for _, item := range items {
		pair, ok := staticListItems(item)
		if !ok || len(pair) != 2 { return nil, false }
		name, ok := staticText(pair[0])
		if !ok { return nil, false }
		typeValue, ok := unwrapParenthesized(pair[1]).(*ast.TypeValueExpr)
		if !ok || typeValue == nil { return nil, false }
		changes = append(changes, TableColumnTypeChange{Name:name, Type:TypeFromAST(typeValue.Type)})
	}
	return changes, true
}

func staticListItems(expression ast.Expr) ([]ast.Expr, bool) {
	expression = unwrapParenthesized(expression)
	list, ok := expression.(*ast.ListExpr)
	if !ok || list == nil { return nil, false }
	return list.Items, true
}

func staticIdentifier(expression ast.Expr) (string, bool) {
	switch node := unwrapParenthesized(expression).(type) {
	case *ast.Identifier:
		return node.Name, true
	default:
		return "", false
	}
}

func staticMType(expression ast.Expr) (Type, bool) {
	expression = unwrapParenthesized(expression)
	if typeValue, ok := expression.(*ast.TypeValueExpr); ok && typeValue != nil {
		result := TypeFromAST(typeValue.Type)
		return result, result.Kind != TypeUnknown
	}
	name, ok := staticIdentifier(expression)
	if !ok { return Type{}, false }
	types := map[string]Type{
		"Any.Type": AnyType(),
		"Text.Type": primitive("text"),
		"Logical.Type": primitive("logical"),
		"Number.Type": primitive("number"),
		"Decimal.Type": primitive("number"),
		"Currency.Type": primitive("number"),
		"Percentage.Type": primitive("number"),
		"Double.Type": primitive("number"),
		"Single.Type": primitive("number"),
		"Int8.Type": primitive("number"),
		"Int16.Type": primitive("number"),
		"Int32.Type": primitive("number"),
		"Int64.Type": primitive("number"),
		"Date.Type": primitive("date"),
		"Time.Type": primitive("time"),
		"DateTime.Type": primitive("datetime"),
		"DateTimeZone.Type": primitive("datetimezone"),
		"Duration.Type": primitive("duration"),
		"Binary.Type": primitive("binary"),
		"Type.Type": primitive("type"),
	}
	result, exists := types[name]
	return result, exists
}
