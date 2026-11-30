package runtime

import (
	"fmt"
	"sort"
)

// TableColumn describes one column in a table's stable schema. TypeName is
// descriptive metadata for now; full M table-type enforcement is a separate
// conformance milestone.
type TableColumn struct {
	Name     string
	TypeName string
	Optional bool
}

// Table is an immutable-by-convention finite table snapshot. Rows are records
// stored in schema order; transformations return new table snapshots.
type Table struct {
	columns []TableColumn
	rows    []Value
}

// NewTable validates a table schema and materialized row records.
func NewTable(columns []TableColumn, rows []Value) (*Table, error) {
	if len(columns) == 0 && len(rows) != 0 {
		return nil, fmt.Errorf("table with rows requires at least one column")
	}
	columnCopy := append([]TableColumn(nil), columns...)
	seen := make(map[string]struct{}, len(columnCopy))
	for _, column := range columnCopy {
		if column.Name == "" { return nil, fmt.Errorf("table column name must not be empty") }
		if _, exists := seen[column.Name]; exists { return nil, fmt.Errorf("duplicate table column %q", column.Name) }
		seen[column.Name] = struct{}{}
	}
	rowCopy := make([]Value, len(rows))
	for rowIndex, row := range rows {
		if row.Kind() != KindRecord { return nil, fmt.Errorf("table row %d: %w: expected record", rowIndex, ErrTypeMismatch) }
		fields, ok := row.Fields()
		if !ok { return nil, fmt.Errorf("table row %d must be materialized", rowIndex) }
		values := make(map[string]Value, len(fields))
		for _, field := range fields {
			if _, exists := seen[field.Name]; !exists { return nil, fmt.Errorf("table row %d has unknown column %q", rowIndex, field.Name) }
			if !field.Value.IsValid() { return nil, fmt.Errorf("table row %d column %q contains an invalid value", rowIndex, field.Name) }
			values[field.Name] = field.Value
		}
		ordered := make([]RecordField, 0, len(columnCopy))
		for _, column := range columnCopy {
			value, exists := values[column.Name]
			if !exists {
				if !column.Optional { return nil, fmt.Errorf("table row %d is missing required column %q", rowIndex, column.Name) }
				value = NullValue()
			}
			ordered = append(ordered, RecordField{Name: column.Name, Value: value})
		}
		normalized, err := RecordValue(ordered...)
		if err != nil { return nil, err }
		rowCopy[rowIndex] = normalized
	}
	return &Table{columns: columnCopy, rows: rowCopy}, nil
}

// TableFromRecords infers an ordered schema from the first record and requires
// subsequent records to have the same field set.
func TableFromRecords(rows []Value) (*Table, error) {
	if len(rows) == 0 { return NewTable(nil, nil) }
	fields, ok := rows[0].Fields()
	if !ok { return nil, fmt.Errorf("first table row must be a materialized record") }
	columns := make([]TableColumn, len(fields))
	for i, field := range fields { columns[i] = TableColumn{Name: field.Name, TypeName: "any"} }
	return NewTable(columns, rows)
}

func (t *Table) clone() *Table {
	if t == nil { return nil }
	return &Table{columns: append([]TableColumn(nil), t.columns...), rows: append([]Value(nil), t.rows...)}
}

func (t *Table) Columns() []TableColumn {
	if t == nil { return nil }
	return append([]TableColumn(nil), t.columns...)
}

func (t *Table) RowCount() int {
	if t == nil { return 0 }
	return len(t.rows)
}

func (t *Table) ColumnNames() []string {
	if t == nil { return nil }
	names := make([]string, len(t.columns))
	for i, column := range t.columns { names[i] = column.Name }
	return names
}

func (t *Table) Rows() []Value {
	if t == nil { return nil }
	return append([]Value(nil), t.rows...)
}

func (t *Table) ToRecords() Value {
	if t == nil { return ListValue() }
	return ListValue(t.rows...)
}

// SelectRows applies a predicate to rows in source order.
func (t *Table) SelectRows(context *EvaluationContext, predicate Value) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	selected := make([]Value, 0, len(t.rows))
	for index, row := range t.rows {
		result, err := invokeHostFunction(predicate, []Value{row}, context)
		if err != nil { return nil, fmt.Errorf("Table.SelectRows row %d: %w", index, err) }
		keep, ok := result.Logical()
		if !ok { return nil, fmt.Errorf("%w: Table.SelectRows predicate must return logical", ErrTypeMismatch) }
		if keep { selected = append(selected, row) }
	}
	return NewTable(t.columns, selected)
}

// AddColumn computes a new value for each row and appends the column to schema.
func (t *Table) AddColumn(context *EvaluationContext, name string, generator Value) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	if name == "" { return nil, fmt.Errorf("column name must not be empty") }
	for _, column := range t.columns { if column.Name == name { return nil, fmt.Errorf("duplicate table column %q", name) } }
	columns := append(t.Columns(), TableColumn{Name: name, TypeName: "any"})
	rows := make([]Value, len(t.rows))
	for index, row := range t.rows {
		value, err := invokeHostFunction(generator, []Value{row}, context)
		if err != nil { return nil, fmt.Errorf("Table.AddColumn row %d: %w", index, err) }
		fields, _ := row.Fields()
		fields = append(fields, RecordField{Name: name, Value: value})
		rows[index], err = RecordValue(fields...)
		if err != nil { return nil, err }
	}
	return NewTable(columns, rows)
}

// Sort orders rows by one column. The comparison rules currently support
// numbers and text; other kinds are rejected.
func (t *Table) Sort(columnName string, descending bool) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	columnExists := false
	for _, column := range t.columns { if column.Name == columnName { columnExists = true; break } }
	if !columnExists { return nil, fmt.Errorf("unknown sort column %q", columnName) }
	rows := t.Rows()
	var sortErr error
	sort.SliceStable(rows, func(i, j int) bool {
		if sortErr != nil { return false }
		left, _, leftErr := rows[i].FieldWithContext(columnName, NewEvaluationContext())
		right, _, rightErr := rows[j].FieldWithContext(columnName, NewEvaluationContext())
		if leftErr != nil { sortErr = leftErr; return false }
		if rightErr != nil { sortErr = rightErr; return false }
		comparison, err := compareValues(left, right)
		if err != nil { sortErr = err; return false }
		if descending { return comparison > 0 }
		return comparison < 0
	})
	if sortErr != nil { return nil, sortErr }
	return NewTable(t.columns, rows)
}
