package runtime

import "fmt"

// recordShapeNames validates and snapshots a scalar or list of field names.
// The output slice is charged before textList materializes the list.
func recordShapeNames(value Value, context *EvaluationContext, operation string) ([]string, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	count := int64(1)
	if value.Kind() == KindList {
		var err error
		count, err = value.ListLengthWithContext(context)
		if err != nil {
			return nil, fmt.Errorf("%s fields: %w", operation, err)
		}
	} else if _, ok := value.Text(); !ok {
		return nil, fmt.Errorf("%s fields must be text or a list of text", operation)
	}
	if err := reserveRecordOperationStorage(context, operation+" field-name snapshot", count, 16); err != nil {
		return nil, err
	}
	return textListOrSingle(value, context)
}

// recordRemoveFields returns a lazy record containing all fields not named by
// the removal set. Field values are never forced while changing record shape.
func recordRemoveFields(args []Value, context *EvaluationContext) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if len(args) < 2 {
		return Value{}, fmt.Errorf("Record.RemoveFields requires record and fields")
	}
	names, err := recordShapeNames(args[1], context, "Record.RemoveFields")
	if err != nil {
		return Value{}, err
	}
	policy, err := recordMissingFieldArgument(args, 2)
	if err != nil {
		return Value{}, err
	}
	fields, err := recordFieldThunks(args[0], context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.RemoveFields record: %w", err)
	}
	if err := reserveRecordOperationStorage(context, "Record.RemoveFields",
		int64(len(names)), 32,
		int64(len(fields)), 64); err != nil {
		return Value{}, err
	}
	if err := reserveRecordOperationStorage(context, "Record.RemoveFields lookup maps", int64(len(fields)), 32, int64(len(names)), 32); err != nil {
		return Value{}, err
	}
	present := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		present[field.Name] = struct{}{}
	}
	remove := make(map[string]struct{}, len(names))
	for _, name := range names {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		if _, found := present[name]; !found && policy == "Error" {
			return Value{}, fmt.Errorf("Record.RemoveFields: field %q not found", name)
		}
		remove[name] = struct{}{}
	}
	out := make([]LazyRecordField, 0, len(fields))
	for _, field := range fields {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		if _, found := remove[field.Name]; !found {
			out = append(out, field)
		}
	}
	return lazyRecordValue(out), nil
}

// recordSelectFields preserves input order while selecting requested fields.
// Duplicate or missing names are errors under MissingField.Error.
func recordSelectFields(args []Value, context *EvaluationContext) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if len(args) < 2 {
		return Value{}, fmt.Errorf("Record.SelectFields requires record and fields")
	}
	names, err := recordShapeNames(args[1], context, "Record.SelectFields")
	if err != nil {
		return Value{}, err
	}
	policy, err := recordMissingFieldArgument(args, 2)
	if err != nil {
		return Value{}, err
	}
	fields, err := recordFieldThunks(args[0], context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.SelectFields record: %w", err)
	}
	if err := reserveRecordOperationStorage(context, "Record.SelectFields",
		int64(len(fields)), 48,
		int64(len(names)), 64); err != nil {
		return Value{}, err
	}
	if err := reserveRecordOperationStorage(context, "Record.SelectFields lookup maps", int64(len(fields)), 32, int64(len(names)), 32); err != nil {
		return Value{}, err
	}
	byName := make(map[string]LazyRecordField, len(fields))
	for _, field := range fields {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		byName[field.Name] = field
	}
	requested := make(map[string]struct{}, len(names))
	for _, name := range names {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		if _, duplicate := requested[name]; duplicate {
			return Value{}, fmt.Errorf("Record.SelectFields: duplicate field %q", name)
		}
		requested[name] = struct{}{}
		if _, found := byName[name]; !found && policy == "Error" {
			return Value{}, fmt.Errorf("Record.SelectFields: field %q not found", name)
		}
	}
	// Power Query M preserves the input record's field order, not the order
	// of the requested names.
	out := make([]LazyRecordField, 0, len(names))
	for _, field := range fields {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		if _, selected := requested[field.Name]; selected {
			out = append(out, field)
			delete(requested, field.Name)
		}
	}
	if policy == "UseNull" {
		missingCount := int64(0)
		for _, name := range names {
			if _, missing := requested[name]; missing {
				missingCount++
			}
		}
		// Reserve all retained missing-field output before the first append.
		// This keeps a rejected multi-field operation from partially charging
		// its output budget.
		if err := reserveRecordOperationStorage(context, "Record.SelectFields missing-field output", missingCount, 96); err != nil {
			return Value{}, err
		}
		for _, name := range names {
			if _, missing := requested[name]; missing {
				if err := context.HostContext().Err(); err != nil {
					return Value{}, err
				}
				out = append(out, LazyRecordField{Name:name, Thunk:NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil })})
			}
		}
	}
	return lazyRecordValue(out), nil
}

// recordRenameFields applies all renames simultaneously. This permits cycles
// such as A->B and B->A while rejecting duplicate source names and collisions
// in the final record shape.
func recordRenameFields(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 || args[1].Kind() != KindList {
		return Value{}, fmt.Errorf("Record.RenameFields renames: %w", ErrTypeMismatch)
	}
	policy, err := recordMissingFieldArgument(args, 2)
	if err != nil {
		return Value{}, err
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	pairCount, err := args[1].ListLengthWithContext(context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.RenameFields renames: %w", err)
	}
	if err := reserveRecordOperationStorage(context, "Record.RenameFields pair snapshot", pairCount, 32); err != nil {
		return Value{}, err
	}
	pairs, err := args[1].ListWithContext(context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.RenameFields renames: %w", err)
	}
	// M accepts either a single {oldName, newName} pair or a list of pairs.
	if len(pairs) == 2 {
		_, firstIsText := pairs[0].Text()
		_, secondIsText := pairs[1].Text()
		if firstIsText && secondIsText {
			pairs = []Value{args[1]}
		}
	}
	fields, err := recordFieldThunks(args[0], context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.RenameFields record: %w", err)
	}
	if err := reserveRecordOperationStorage(context, "Record.RenameFields",
		int64(len(fields)), 80,
		int64(len(pairs)), 64); err != nil {
		return Value{}, err
	}
	if err := reserveRecordOperationStorage(context, "Record.RenameFields source index", int64(len(fields)), 32); err != nil {
		return Value{}, err
	}
	index := make(map[string]int, len(fields))
	for i, field := range fields {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		index[field.Name] = i
	}
	type renamePair struct {
		oldName string
		newName string
	}
	if err := reserveRecordOperationStorage(context, "Record.RenameFields normalized pairs and source set", int64(len(pairs)), 64); err != nil {
		return Value{}, err
	}
	// Reserve all pair-value snapshots in one operation. Incremental per-pair
	// reservations could leave the evaluation budget partially charged when a
	// later pair cannot be materialized.
	if err := reserveRecordOperationStorage(context, "Record.RenameFields pair values", int64(len(pairs)), 32); err != nil {
		return Value{}, err
	}
	normalized := make([]renamePair, 0, len(pairs))
	missingCount := int64(0)
	renamed := make(map[string]struct{}, len(pairs))
	for i, pair := range pairs {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		pairLength, pairErr := pair.ListLengthWithContext(context)
		if pairErr != nil || pairLength != 2 {
			return Value{}, fmt.Errorf("Record.RenameFields rename %d must contain two text values", i)
		}
		values, pairErr := pair.ListWithContext(context)
		if pairErr != nil || len(values) != 2 {
			return Value{}, fmt.Errorf("Record.RenameFields rename %d must contain two text values", i)
		}
		oldName, oldOK := values[0].Text()
		newName, newOK := values[1].Text()
		if !oldOK || !newOK {
			return Value{}, fmt.Errorf("Record.RenameFields rename %d must contain two text values", i)
		}
		if _, duplicate := renamed[oldName]; duplicate {
			return Value{}, fmt.Errorf("Record.RenameFields: field %q renamed more than once", oldName)
		}
		renamed[oldName] = struct{}{}
		if _, found := index[oldName]; !found {
			switch policy {
			case "Ignore":
				continue
			case "UseNull":
				missingCount++
			default:
				return Value{}, fmt.Errorf("Record.RenameFields: field %q not found", oldName)
			}
		}
		normalized = append(normalized, renamePair{oldName: oldName, newName: newName})
	}
	// Reserve every retained UseNull output and the final-name validation
	// workspace before changing the local output shape. This makes all
	// predictable workspace-budget failures happen before output construction.
	// Reserve both output growth and final-name validation in one atomic
	// budget operation. If either workspace cannot fit, neither reservation
	// is charged and no output construction has started.
	if err := reserveRecordOperationStorage(context, "Record.RenameFields output and final-name workspace",
		missingCount, 96,
		int64(len(fields))+missingCount, 32); err != nil {
		return Value{}, err
	}
	for _, pair := range normalized {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		fieldIndex, found := index[pair.oldName]
		if !found {
			if err := context.HostContext().Err(); err != nil {
				return Value{}, err
			}
			fields = append(fields, LazyRecordField{Name: pair.newName, Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil })})
			continue
		}
		fields[fieldIndex].Name = pair.newName
	}
	outputNames := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		if _, duplicate := outputNames[field.Name]; duplicate {
			return Value{}, fmt.Errorf("Record.RenameFields: duplicate output field %q", field.Name)
		}
		outputNames[field.Name] = struct{}{}
	}
	return lazyRecordValue(fields), nil
}

func recordMissingFieldArgument(args []Value, index int) (string, error) {
	if len(args) <= index || args[index].Kind() == KindNull {
		return "Error", nil
	}
	return missingFieldPolicy(args[index])
}
