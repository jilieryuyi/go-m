package runtime

import (
	"fmt"
	"strings"
)

func tableTransformColumnNames(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 || len(args) > 3 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.TransformColumnNames: %w", ErrTypeMismatch)
	}
	table, _ := args[0].Table()
	if args[1].Kind() != KindFunction {
		return Value{}, fmt.Errorf("Table.TransformColumnNames nameGenerator must be a function")
	}
	if context == nil { context = NewEvaluationContext() }

	maxLength := 0
	comparer := Value{}
	if len(args) == 3 && args[2].Kind() != KindNull {
		if args[2].Kind() != KindRecord { return Value{}, fmt.Errorf("Table.TransformColumnNames options must be a record") }
		options, err := args[2].FieldsWithContext(context)
		if err != nil { return Value{}, err }
		for _, option := range options {
			switch option.Name {
			case "MaxLength":
				maxLength, err = textIndexArgument(option.Value, "Table.TransformColumnNames MaxLength")
				if err != nil || maxLength == 0 {
					return Value{}, fmt.Errorf("Table.TransformColumnNames MaxLength must be a positive integer")
				}
			case "Comparer":
				if option.Value.Kind() != KindFunction { return Value{}, fmt.Errorf("Table.TransformColumnNames Comparer must be a function") }
				comparer = option.Value
			default:
				return Value{}, fmt.Errorf("Table.TransformColumnNames: unsupported option %q", option.Name)
			}
		}
	}

	// The source snapshot is temporary; the workspace reservation covers
	// rename maps and names retained by the lazy plan.
	if err := context.HostContext().Err(); err != nil { return Value{}, err }
	staging := newRetainedByteReservation(context)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, table.columns, "Table.TransformColumnNames input schema snapshot"); err != nil { return Value{}, err }
	planReservation := newRetainedByteReservation(context)
	defer planReservation.Release()
	if err := planReservation.Reserve(int64(len(table.columns)) * 160); err != nil {
		return Value{}, fmt.Errorf("Table.TransformColumnNames workspace: %w", err)
	}
	columns := table.Columns()
	if err := context.HostContext().Err(); err != nil { return Value{}, err }
	renames := make(map[string]string, len(columns))
	outputNames := make([]string, 0, len(columns))
	sourceNames := make([]string, len(columns))
	for i := range columns {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		oldName := columns[i].Name
		sourceNames[i] = oldName
		generated, err := invokeMFunctionWithBudgetedArg(args[1], TextValue(oldName), context, "Table.TransformColumnNames nameGenerator")
		if err != nil { return Value{}, fmt.Errorf("Table.TransformColumnNames column %q: %w", oldName, err) }
		newName, ok := generated.Text()
		if !ok { return Value{}, fmt.Errorf("Table.TransformColumnNames column %q: %w: name generator must return text", oldName, ErrTypeMismatch) }
		if maxLength > 0 { newName = truncateMText(newName, maxLength) }
		if newName == "" { return Value{}, fmt.Errorf("Table.TransformColumnNames column %q: generated name must not be empty", oldName) }
		for j, previous := range outputNames {
			if err := context.HostContext().Err(); err != nil { return Value{}, err }
			equal, compareErr := tableColumnNamesEqual(comparer, newName, previous, context)
			if compareErr != nil { return Value{}, fmt.Errorf("Table.TransformColumnNames compare %q and %q: %w", newName, previous, compareErr) }
			if equal { return Value{}, fmt.Errorf("Table.TransformColumnNames: columns %q and %q both generate equivalent name %q", columns[j].Name, oldName, newName) }
		}
		renames[oldName] = newName
		outputNames = append(outputNames, newName)
		columns[i].Name = newName
	}

	if err := context.HostContext().Err(); err != nil { return Value{}, err }
	if err := planReservation.Reserve(int64(len(columns)) * 96); err != nil {
		return Value{}, fmt.Errorf("Table.TransformColumnNames lineage workspace: %w", err)
	}
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate()
		if openErr != nil { return nil, openErr }
		return &transformTableIterator{inner:inner, label:"Table.TransformColumnNames", transform:func(row Value, rowContext *EvaluationContext) (Value, error) {
			fields, fieldErr := row.FieldsWithContext(rowContext)
			if fieldErr != nil { return Value{}, fieldErr }
			for i := range fields { if renamed, found := renames[fields[i].Name]; found { fields[i].Name = renamed } }
			return RecordValue(fields...)
		}}, nil
	})
	if err != nil { return Value{}, err }
	if err := reserveLazyProjectionSchema(context, len(columns), "Table.TransformColumnNames"); err != nil { return Value{}, err }
	result.planOperation = "TransformColumnNames"
	result.planDetails = fmt.Sprintf("renames=%v maxLength=%d comparer=%t", renames, maxLength, comparer.Kind() == KindFunction)
	result.planSources = []*Table{table}
	lineageOverrides := make(map[string]string, len(columns))
	for i, column := range columns {
		lineageOverrides[column.Name] = sourceNames[i]
	}
	result.columnLineage = tableIdentityColumnLineage(table, columns, lineageOverrides)
	// The plan retains its rename map, source-name map, and lineage workspace.
	// Transfer those charges only after every construction step succeeds.
	planReservation.Detach()
	return TableValue(result), nil
}

func truncateMText(value string, maxLength int) string {
	runes := []rune(value)
	if len(runes) <= maxLength { return value }
	return string(runes[:maxLength])
}

func tableColumnNamesEqual(comparer Value, left, right string, context *EvaluationContext) (bool, error) {
	// An omitted Comparer is represented by the zero Value (KindInvalid);
	// treat it exactly like an explicit null so the default ordinal comparison
	// is used instead of invoking a non-function value.
	if !comparer.IsValid() || comparer.Kind() == KindNull { return left == right, nil }
	result, err := invokeMFunctionWithBudgetedArgs2(comparer, TextValue(left), TextValue(right), context, "Table.TransformColumnNames comparer")
	if err != nil { return false, err }
	number, ok := result.Number()
	if !ok { return false, fmt.Errorf("comparer must return a number") }
	return number.Sign() == 0, nil
}

// Comparer functions follow the M comparer convention: negative, zero,
// positive values indicate less-than, equal, and greater-than respectively.
func comparerFunction(name string, foldCase bool) *NativeFunction {
	return stdlibFunction(name, []string{"x", "y"}, textBinary, func(args []Value, _ *EvaluationContext) (Value, error) {
		left, _ := args[0].Text()
		right, _ := args[1].Text()
		if foldCase {
			if strings.EqualFold(left, right) { return NumberFromInt64(0), nil }
			left, right = strings.ToLower(left), strings.ToLower(right)
		}
		return NumberFromInt64(int64(strings.Compare(left, right))), nil
	})
}

