package runtime

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

// TableColumnTypeTransform declares the target M type for one table column.
type TableColumnTypeTransform struct {
	Column string
	Type semantic.Type
}

// TransformColumnTypesLazy converts selected columns while preserving lazy row
// consumption. The resulting schema carries the requested structured types.
func (t *Table) TransformColumnTypesLazy(operations []TableColumnTypeTransform) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	columns := t.Columns()
	targets := make(map[string]semantic.Type, len(operations))
	for _, operation := range operations {
		if operation.Column == "" { return nil, fmt.Errorf("Table.TransformColumnTypes column name must not be empty") }
		if _, exists := targets[operation.Column]; exists { return nil, fmt.Errorf("Table.TransformColumnTypes duplicate column %q", operation.Column) }
		index := tableColumnIndex(columns, operation.Column)
		if index < 0 { return nil, fmt.Errorf("Table.TransformColumnTypes unknown column %q", operation.Column) }
		if !supportedColumnConversionType(operation.Type) { return nil, fmt.Errorf("Table.TransformColumnTypes column %q: unsupported target type %s", operation.Column, operation.Type.String()) }
		target := cloneType(operation.Type)
		targets[operation.Column] = target
		columns[index].Type = &target
		columns[index].TypeName = target.String()
	}
	return NewLazyTable(columns, func() (TableRowIterator, error) {
		source, err := t.Iterate()
		if err != nil { return nil, err }
		return &transformTableIterator{inner: source, label: "Table.TransformColumnTypes", transform: func(row Value, context *EvaluationContext) (Value, error) {
			fields, err := row.FieldsWithContext(context)
			if err != nil { return Value{}, err }
			for i := range fields {
				target, selected := targets[fields[i].Name]
				if !selected { continue }
				converted, convertErr := convertColumnValue(fields[i].Value, target)
				if convertErr != nil { return Value{}, fmt.Errorf("column %q: %w", fields[i].Name, convertErr) }
				fields[i].Value = converted
			}
			return RecordValue(fields...)
		}}, nil
	})
}

func supportedColumnConversionType(target semantic.Type) bool {
	if target.Kind == semantic.TypeNullable {
		return target.Item != nil && supportedColumnConversionType(*target.Item)
	}
	return target.Kind == semantic.TypePrimitive && (target.Name == "number" || target.Name == "text" || target.Name == "logical")
}

func convertColumnValue(value Value, target semantic.Type) (Value, error) {
	if target.Kind == semantic.TypeNullable {
		if value.Kind() == KindNull { return value, nil }
		return convertColumnValue(value, *target.Item)
	}
	if value.Kind() == KindNull { return value, nil }
	switch target.Name {
	case "number":
		if value.Kind() == KindNumber { return value, nil }
		if value.Kind() != KindText { return Value{}, fmt.Errorf("cannot convert %v to number: %w", value.Kind(), ErrTypeMismatch) }
		text, _ := value.Text()
		parsed, ok := new(big.Rat).SetString(strings.TrimSpace(text))
		if !ok { return Value{}, fmt.Errorf("cannot parse %q as a culture-invariant number", text) }
		return NumberValue(parsed), nil
	case "text":
		if value.Kind() == KindText { return value, nil }
		return TextValue(value.String()), nil
	case "logical":
		if value.Kind() == KindLogical { return value, nil }
		if value.Kind() == KindNumber {
			n, _ := value.Number()
			if n.Cmp(new(big.Rat)) == 0 { return LogicalValue(false), nil }
			if n.Cmp(new(big.Rat).SetInt64(1)) == 0 { return LogicalValue(true), nil }
			return Value{}, fmt.Errorf("numeric logical conversion accepts only 0 or 1")
		}
		if value.Kind() == KindText {
			text, _ := value.Text()
			switch strings.ToLower(strings.TrimSpace(text)) {
			case "true": return LogicalValue(true), nil
			case "false": return LogicalValue(false), nil
			}
		}
		return Value{}, fmt.Errorf("cannot convert %q to logical: %w", value.String(), ErrTypeMismatch)
	default:
		return Value{}, fmt.Errorf("unsupported target type %s", target.String())
	}
}
