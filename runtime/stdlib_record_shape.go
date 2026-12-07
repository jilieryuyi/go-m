package runtime

import "fmt"

// recordRemoveFields returns a lazy record containing all fields not named by
// the removal set. Field values are never forced while changing record shape.
func recordRemoveFields(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 {
		return Value{}, fmt.Errorf("Record.RemoveFields requires record and fields")
	}
	names, err := textListOrSingle(args[1], context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.RemoveFields fields: %w", err)
	}
	fields, err := recordFieldThunks(args[0], context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.RemoveFields record: %w", err)
	}
	if err := reserveRecordOperationStorage(context, "Record.RemoveFields",
		int64(len(names)), 48,
		int64(len(fields)), 32); err != nil {
		return Value{}, err
	}
	remove := make(map[string]struct{}, len(names))
	for _, name := range names {
		remove[name] = struct{}{}
	}
	out := make([]LazyRecordField, 0, len(fields))
	for _, field := range fields {
		if _, found := remove[field.Name]; !found {
			out = append(out, field)
		}
	}
	return lazyRecordValue(out), nil
}

// recordSelectFields selects fields in the order requested by the caller.
// Duplicate or missing names are errors; selected field thunks remain lazy.
func recordSelectFields(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 {
		return Value{}, fmt.Errorf("Record.SelectFields requires record and fields")
	}
	names, err := textListOrSingle(args[1], context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.SelectFields fields: %w", err)
	}
	fields, err := recordFieldThunks(args[0], context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.SelectFields record: %w", err)
	}
	if err := reserveRecordOperationStorage(context, "Record.SelectFields",
		int64(len(fields)), 48,
		int64(len(names)), 80); err != nil {
		return Value{}, err
	}
	byName := make(map[string]LazyRecordField, len(fields))
	for _, field := range fields {
		byName[field.Name] = field
	}
	out := make([]LazyRecordField, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if _, duplicate := seen[name]; duplicate {
			return Value{}, fmt.Errorf("Record.SelectFields: duplicate field %q", name)
		}
		seen[name] = struct{}{}
		field, found := byName[name]
		if !found {
			return Value{}, fmt.Errorf("Record.SelectFields: field %q not found", name)
		}
		out = append(out, field)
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
	if context == nil {
		context = NewEvaluationContext()
	}
	pairs, err := args[1].ListWithContext(context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.RenameFields renames: %w", err)
	}
	fields, err := recordFieldThunks(args[0], context)
	if err != nil {
		return Value{}, fmt.Errorf("Record.RenameFields record: %w", err)
	}
	if err := reserveRecordOperationStorage(context, "Record.RenameFields",
		int64(len(fields)), 48,
		int64(len(pairs)), 96); err != nil {
		return Value{}, err
	}
	index := make(map[string]int, len(fields))
	for i, field := range fields {
		index[field.Name] = i
	}
	renamed := make(map[string]struct{}, len(pairs))
	for i, pair := range pairs {
		values, pairErr := pair.ListWithContext(context)
		if pairErr != nil || len(values) != 2 {
			return Value{}, fmt.Errorf("Record.RenameFields rename %d must contain two text values", i)
		}
		oldName, oldOK := values[0].Text()
		newName, newOK := values[1].Text()
		if !oldOK || !newOK {
			return Value{}, fmt.Errorf("Record.RenameFields rename %d must contain two text values", i)
		}
		fieldIndex, found := index[oldName]
		if !found {
			return Value{}, fmt.Errorf("Record.RenameFields: field %q not found", oldName)
		}
		if _, duplicate := renamed[oldName]; duplicate {
			return Value{}, fmt.Errorf("Record.RenameFields: field %q renamed more than once", oldName)
		}
		renamed[oldName] = struct{}{}
		fields[fieldIndex].Name = newName
	}
	outputNames := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		if _, duplicate := outputNames[field.Name]; duplicate {
			return Value{}, fmt.Errorf("Record.RenameFields: duplicate output field %q", field.Name)
		}
		outputNames[field.Name] = struct{}{}
	}
	return lazyRecordValue(fields), nil
}
