package semantic

import (
	"fmt"
	"strings"
)

// SelectTableColumns returns a detached table type containing exactly the
// requested columns, in request order. Unknown columns are errors, including
// for open records: an open schema does not prove that a requested field exists.
func SelectTableColumns(source Type, columns []string) (Type, error) {
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	seen := make(map[string]struct{}, len(columns))
	selected := Type{Kind: TypeRecord}
	for _, name := range columns {
		if _, duplicate := seen[name]; duplicate {
			return Type{}, fmt.Errorf("duplicate selected column %q", name)
		}
		seen[name] = struct{}{}
		field, ok := findTypeField(row.Fields, name)
		if !ok { return Type{}, fmt.Errorf("table schema has no column %q", name) }
		selected.Fields = append(selected.Fields, cloneTypeField(field))
	}
	// Selecting an explicit set of columns closes the resulting row shape.
	return Type{Kind: TypeTable, Row: typePointer(selected)}, nil
}

// RemoveTableColumns returns a detached table type without the named columns.
// The operation is all-or-nothing and rejects duplicate or unknown names.
func RemoveTableColumns(source Type, columns []string) (Type, error) {
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	remove := make(map[string]struct{}, len(columns))
	for _, name := range columns {
		if _, duplicate := remove[name]; duplicate {
			return Type{}, fmt.Errorf("duplicate removed column %q", name)
		}
		if _, ok := findTypeField(row.Fields, name); !ok {
			return Type{}, fmt.Errorf("table schema has no column %q", name)
		}
		remove[name] = struct{}{}
	}
	result := Type{Kind: TypeRecord, Open: row.Open}
	for _, field := range row.Fields {
		if _, excluded := remove[field.Name]; !excluded { result.Fields = append(result.Fields, cloneTypeField(field)) }
	}
	return Type{Kind: TypeTable, Row: typePointer(result)}, nil
}

// RenameTableColumns renames columns using oldName -> newName pairs. All
// source names must exist, source names must be unique, and the final schema
// must not contain duplicate names. Original field order and field contracts
// are preserved.
func RenameTableColumns(source Type, renames [][2]string) (Type, error) {
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	renameByName := make(map[string]string, len(renames))
	for _, pair := range renames {
		oldName, newName := pair[0], pair[1]
		if strings.TrimSpace(oldName) == "" || strings.TrimSpace(newName) == "" {
			return Type{}, fmt.Errorf("column rename names must not be empty")
		}
		if _, duplicate := renameByName[oldName]; duplicate {
			return Type{}, fmt.Errorf("column %q is renamed more than once", oldName)
		}
		if _, exists := findTypeField(row.Fields, oldName); !exists {
			return Type{}, fmt.Errorf("table schema has no column %q", oldName)
		}
		renameByName[oldName] = newName
	}
	result := Type{Kind: TypeRecord, Open: row.Open}
	seen := make(map[string]struct{}, len(row.Fields))
	for _, field := range row.Fields {
		if renamed, ok := renameByName[field.Name]; ok { field.Name = renamed }
		if _, duplicate := seen[field.Name]; duplicate {
			return Type{}, fmt.Errorf("renaming produces duplicate column %q", field.Name)
		}
		seen[field.Name] = struct{}{}
		result.Fields = append(result.Fields, cloneTypeField(field))
	}
	return Type{Kind: TypeTable, Row: typePointer(result)}, nil
}

// AddTableColumn returns a detached table type with a new required column.
// Existing columns cannot be overwritten; the new column's type is supplied
// by the caller after analyzing the column-generator expression.
func AddTableColumn(source Type, name string, columnType Type) (Type, error) {
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	if strings.TrimSpace(name) == "" { return Type{}, fmt.Errorf("new column name must not be empty") }
	if _, exists := findTypeField(row.Fields, name); exists {
		return Type{}, fmt.Errorf("table schema already contains column %q", name)
	}
	result := cloneType(row)
	result.Fields = append(result.Fields, TypeField{Name:name, Type:cloneType(columnType)})
	return Type{Kind: TypeTable, Row:typePointer(result)}, nil
}

func tableRowRecord(source Type) (Type, error) {
	if source.Kind != TypeTable || source.Row == nil || source.Row.Kind != TypeRecord {
		return Type{}, fmt.Errorf("expected table with a known record row type, got %s", source.String())
	}
	return cloneType(*source.Row), nil
}

func cloneTypeField(field TypeField) TypeField {
	return TypeField{Name:field.Name, Type:cloneType(field.Type), Optional:field.Optional}
}


// TableColumnTransform describes one statically known column transformation.
type TableColumnTransform struct {
	Name string
	Type Type
}

// TransformTableColumnSchemas returns a detached table schema with transformed field types.
func TransformTableColumnSchemas(source Type, transforms []TableColumnTransform) (Type, error) {
	row, err := tableRowRecord(source)
	if err != nil { return Type{}, err }
	byName := make(map[string]Type, len(transforms))
	for _, transform := range transforms {
		if strings.TrimSpace(transform.Name) == "" { return Type{}, fmt.Errorf("transformed column name must not be empty") }
		if _, duplicate := byName[transform.Name]; duplicate { return Type{}, fmt.Errorf("column %q is transformed more than once", transform.Name) }
		if _, exists := findTypeField(row.Fields, transform.Name); !exists { return Type{}, fmt.Errorf("table schema has no column %q", transform.Name) }
		byName[transform.Name] = cloneType(transform.Type)
	}
	result := cloneType(row)
	for i := range result.Fields { if typ, ok := byName[result.Fields[i].Name]; ok { result.Fields[i].Type = typ } }
	return Type{Kind: TypeTable, Row: typePointer(result)}, nil
}
