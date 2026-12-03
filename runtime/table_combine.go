package runtime

import (
	"fmt"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

func tableCombine(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 1 || args[0].Kind() != KindList {
		return Value{}, fmt.Errorf("Table.Combine tables: %w", ErrTypeMismatch)
	}
	values, err := args[0].ListWithContext(context)
	if err != nil { return Value{}, fmt.Errorf("Table.Combine tables: %w", err) }
	tables := make([]*Table, len(values))
	for i, value := range values {
		table, ok := value.Table()
		if !ok || table == nil { return Value{}, fmt.Errorf("Table.Combine item %d: expected table", i) }
		tables[i] = table
	}

	var names []string
	var declaredSchema []TableColumn
	if len(args) > 1 && args[1].Kind() != KindNull {
		switch args[1].Kind() {
		case KindList:
			names, err = textList(args[1], context)
			if err != nil { return Value{}, fmt.Errorf("Table.Combine columns: %w", err) }
		case KindType:
			declaredSchema, err = tableColumnsFromTypeValue(args[1])
			if err != nil { return Value{}, fmt.Errorf("Table.Combine schema: %w", err) }
			for _, column := range declaredSchema { names = append(names, column.Name) }
		default:
			return Value{}, fmt.Errorf("Table.Combine columns must be a list of column names or a table type")
		}
		if len(names) == 0 { return Value{}, fmt.Errorf("Table.Combine columns must not be empty") }
		seen := make(map[string]struct{}, len(names))
		for _, name := range names {
			if name == "" { return Value{}, fmt.Errorf("Table.Combine column name must not be empty") }
			if _, exists := seen[name]; exists { return Value{}, fmt.Errorf("Table.Combine duplicate column %q", name) }
			seen[name] = struct{}{}
		}
	} else {
		seen := make(map[string]struct{})
		for _, table := range tables {
			for _, column := range table.columns {
				if _, exists := seen[column.Name]; exists { continue }
				seen[column.Name] = struct{}{}
				names = append(names, column.Name)
			}
		}
	}
	columns := make([]TableColumn, len(names))
	for i, name := range names {
		columns[i] = TableColumn{Name:name, TypeName:"any", Type:&semantic.Type{Kind:semantic.TypeAny}, Optional:true}
		if len(declaredSchema) > 0 {
			columns[i] = declaredSchema[i]
			continue
		}
		var merged semantic.Type
		hasType := false
		allPresent := len(tables) > 0
		optional := false
		for _, table := range tables {
			index := tableColumnIndex(table.columns, name)
			if index < 0 {
				allPresent = false
				continue
			}
			candidate := table.columns[index]
			optional = optional || candidate.Optional
			candidateType := semanticTypeFromName(candidate.TypeName)
			if candidate.Type != nil { candidateType = *candidate.Type }
			if !hasType {
				merged = candidateType
				hasType = true
			} else {
				merged = mergeSemanticTypes(merged, candidateType)
			}
		}
		if hasType {
			columns[i].Type = &merged
			columns[i].TypeName = merged.String()
		}
		columns[i].Optional = optional || !allPresent
	}
	if len(tables) == 0 {
		empty, err := NewTable(columns, nil)
		if err != nil { return Value{}, err }
		return TableValue(empty), nil
	}
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		return &tableCombineIterator{tables:tables, columns:columns}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "Combine"
	result.planDetails = fmt.Sprintf("tables=%d, columns=%s", len(tables), strings.Join(names, ","))
	result.planSources = append([]*Table(nil), tables...)
	return TableValue(result), nil
}

func sameSemanticType(left, right *semantic.Type) bool {
	if left == nil || right == nil { return left == nil && right == nil }
	return left.String() == right.String()
}

type tableCombineIterator struct {
	tables []*Table
	columns []TableColumn
	index int
	current TableRowIterator
	closed bool
	closeErr error
	pendingRow Value
	hasPendingRow bool
}

func (it *tableCombineIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed { return Value{}, false, nil }
	for it.index < len(it.tables) {
		if context != nil {
			if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
		}
		if it.current == nil {
			iterator, err := it.tables[it.index].Iterate()
			if err != nil { return Value{}, false, fmt.Errorf("Table.Combine input %d: %w", it.index, err) }
			it.current = iterator
		}
		var row Value
		if it.hasPendingRow {
			row = it.pendingRow
		} else {
			var ok bool
			var err error
			row, ok, err = it.current.Next(context)
			if err != nil { return Value{}, false, fmt.Errorf("Table.Combine input %d: %w", it.index, err) }
			if !ok {
				// Detach before closing so an outer error path cannot close the
				// same exhausted iterator a second time.
				current := it.current
				it.current = nil
				closeErr := current.Close()
				it.index++
				if closeErr != nil { return Value{}, false, fmt.Errorf("Table.Combine input %d close: %w", it.index-1, closeErr) }
				continue
			}
			it.pendingRow = row
			it.hasPendingRow = true
		}
		{
			fields, err := row.FieldsWithContext(context)
			if err != nil { return Value{}, false, fmt.Errorf("Table.Combine input %d row conversion: %w", it.index, err) }
			byName := make(map[string]Value, len(fields))
			for _, field := range fields { byName[field.Name] = field.Value }
			// Preserve absence separately from an explicit null. The table
			// schema boundary normalizes omitted Optional fields to null; emitting
			// a present null here would incorrectly require a Nullable column.
			ordered := make([]RecordField, 0, len(it.columns))
			for _, column := range it.columns {
				value, exists := byName[column.Name]
				if !exists { continue }
				ordered = append(ordered, RecordField{Name:column.Name, Value:value})
			}
			result, err := RecordValue(ordered...)
			if err != nil { return Value{}, false, err }
			it.pendingRow = Value{}
			it.hasPendingRow = false
			return result, true, nil
		}
	}
	it.closed = true
	return Value{}, false, nil
}

func (it *tableCombineIterator) Close() error {
	if it.closed { return it.closeErr }
	it.closed = true
	it.pendingRow = Value{}
	it.hasPendingRow = false
	if it.current != nil {
		current := it.current
		it.current = nil
		it.closeErr = current.Close()
	}
	return it.closeErr
}
