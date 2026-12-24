package runtime

import (
	"fmt"
	"unsafe"
)

// recordShapeNames validates and snapshots a scalar or list of field names.
// It indexes the source list directly instead of materializing an intermediate
// []Value, so the single reservation covers the retained []string snapshot.
func recordShapeNames(value Value, context *EvaluationContext, operation string) ([]string, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if name, ok := value.Text(); ok {
		if err := reserveRecordOperationStorage(context, operation+" field-name snapshot", 1, 16); err != nil {
			return nil, err
		}
		return []string{name}, nil
	}
	if value.Kind() != KindList {
		return nil, fmt.Errorf("%s fields must be text or a list of text", operation)
	}
	count, known := value.ListLength()
	if !known {
		var err error
		count, err = value.ListLengthWithContext(context)
		if err != nil {
			return nil, fmt.Errorf("%s fields: %w", operation, err)
		}
	}
	if count > int64(int(^uint(0)>>1)) {
		return nil, fmt.Errorf("%s field-name snapshot is too large", operation)
	}
	if err := reserveRecordOperationStorage(context, operation+" field-name snapshot", count, 16); err != nil {
		return nil, err
	}
	names := make([]string, int(count))
	for index := int64(0); index < count; index++ {
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		item, err := value.ListItem(context, index)
		if err != nil {
			return nil, fmt.Errorf("%s field %d: %w", operation, index, err)
		}
		name, ok := item.Text()
		if !ok {
			return nil, fmt.Errorf("%w: expected text at list index %d", ErrTypeMismatch, index)
		}
		names[index] = name
	}
	return names, nil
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
	// Reserve result-shape and lookup-map workspaces together so a
	// rejected operation cannot retain only the first part of its budget.
	if err := reserveRecordOperationStorage(context, "Record.RemoveFields workspaces",
		int64(len(names)), 32,
		int64(len(fields)), 64,
		int64(len(fields)), 32,
		int64(len(names)), 32); err != nil {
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
	// Reserve output-shape and lookup-map workspaces as one budget
	// transaction. Missing-field output is counted and reserved separately
	// after the index is built, but before result construction.
	if err := reserveRecordOperationStorage(context, "Record.SelectFields workspaces",
		int64(len(fields)), 48,
		int64(len(names)), 64,
		int64(len(fields)), 32,
		int64(len(names)), 32); err != nil {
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
	// Count UseNull fields before constructing the output. In particular,
	// do not append selected source fields and only then discover that the
	// missing-field output reservation cannot fit the evaluation budget.
	missingCount := int64(0)
	if policy == "UseNull" {
		for _, name := range names {
			if err := context.HostContext().Err(); err != nil {
				return Value{}, err
			}
			if _, found := byName[name]; !found {
				missingCount++
			}
		}
		if err := reserveRecordOperationStorage(context, "Record.SelectFields missing-field output", missingCount, 96); err != nil {
			return Value{}, err
		}
	}

	// Power Query M preserves the input record's field order, not the order
	// of the requested names. All predictable output reservations have
	// succeeded before this first append.
	out := make([]LazyRecordField, 0, len(names))
	for _, field := range fields {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		if _, selected := requested[field.Name]; selected {
			out = append(out, field)
		}
	}
	if policy == "UseNull" {
		for _, name := range names {
			if err := context.HostContext().Err(); err != nil {
				return Value{}, err
			}
			if _, found := byName[name]; !found {
				out = append(out, LazyRecordField{Name: name, Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					return NullValue(), nil
				})})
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
	if err != nil { return Value{}, err }
	if context == nil { context = NewEvaluationContext() }
	pairCount, err := args[1].ListLengthWithContext(context)
	if err != nil { return Value{}, fmt.Errorf("Record.RenameFields renames: %w", err) }
	if err := reserveRecordOperationStorage(context, "Record.RenameFields pair snapshot", pairCount, 32); err != nil { return Value{}, err }
	pairs, err := args[1].ListWithContext(context)
	if err != nil { return Value{}, fmt.Errorf("Record.RenameFields renames: %w", err) }
	// M accepts either a single {oldName, newName} pair or a list of pairs.
	if len(pairs) == 2 {
		_, firstIsText := pairs[0].Text()
		_, secondIsText := pairs[1].Text()
		if firstIsText && secondIsText { pairs = []Value{args[1]} }
	}
	fields, err := recordFieldThunks(args[0], context)
	if err != nil { return Value{}, fmt.Errorf("Record.RenameFields record: %w", err) }
	// The source lookup, duplicate-old-name set, and final-name collision set
	// share one map allocation. Its capacity covers every source field plus
	// every distinct requested old name, including MissingField.UseNull adds.
	if err := reserveRecordOperationStorage(context, "Record.RenameFields combined name index",
		int64(len(fields))+int64(len(pairs)), 32,
		int64(len(fields)), 80,
		int64(len(pairs)), 64,
		int64(len(pairs)), 32); err != nil {
		return Value{}, err
	}
	type renameIndexEntry struct {
		fieldIndex int
		hasField bool
		renamed bool
	}
	index := make(map[string]renameIndexEntry, len(fields)+len(pairs))
	for i, field := range fields {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		index[field.Name] = renameIndexEntry{fieldIndex:i, hasField:true}
	}
	type renamePair struct { oldName, newName string }
	// Reserve the normalized pair slice and the eager two-value pair snapshots
	// as one transaction. The fast path below reads already-materialized pairs
	// without a second budget charge; lazy pairs retain the contextual fallback.
	if err := reserveRecordOperationStorage(context, "Record.RenameFields pair-processing workspace",
		int64(len(pairs)), 64,
		int64(len(pairs)), int64(2)*int64(unsafe.Sizeof(Value{}))); err != nil {
		return Value{}, err
	}
	normalized := make([]renamePair, 0, len(pairs))
	missingCount := int64(0)
	for i, pair := range pairs {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		pairLength, pairErr := pair.ListLengthWithContext(context)
		if pairErr != nil || pairLength != 2 { return Value{}, fmt.Errorf("Record.RenameFields rename %d must contain two text values", i) }
		values, materialized := pair.List()
		if !materialized {
			values, pairErr = pair.ListWithContext(context)
			if pairErr != nil { return Value{}, fmt.Errorf("Record.RenameFields rename %d: %w", i, pairErr) }
		}
		if len(values) != 2 { return Value{}, fmt.Errorf("Record.RenameFields rename %d must contain two text values", i) }
		oldName, oldOK := values[0].Text()
		newName, newOK := values[1].Text()
		if !oldOK || !newOK { return Value{}, fmt.Errorf("Record.RenameFields rename %d must contain two text values", i) }
		entry := index[oldName]
		if entry.renamed { return Value{}, fmt.Errorf("Record.RenameFields: field %q renamed more than once", oldName) }
		entry.renamed = true
		index[oldName] = entry
		if !entry.hasField {
			switch policy {
			case "Ignore":
				continue
			case "UseNull":
				missingCount++
			default:
				return Value{}, fmt.Errorf("Record.RenameFields: field %q not found", oldName)
			}
		}
		normalized = append(normalized, renamePair{oldName:oldName, newName:newName})
	}
	if err := reserveRecordOperationStorage(context, "Record.RenameFields missing output fields", missingCount, 96); err != nil { return Value{}, err }
	for _, pair := range normalized {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		entry := index[pair.oldName]
		if !entry.hasField {
			fields = append(fields, LazyRecordField{Name:pair.newName, Thunk:NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil })})
			continue
		}
		fields[entry.fieldIndex].Name = pair.newName
	}
	// All source lookups and old-name duplicate checks are complete. Reuse
	// the same capacity-reserved map for final-name collision validation.
	clear(index)
	for _, field := range fields {
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		if _, duplicate := index[field.Name]; duplicate {
			return Value{}, fmt.Errorf("Record.RenameFields: duplicate output field %q", field.Name)
		}
		index[field.Name] = renameIndexEntry{}
	}
	return lazyRecordValue(fields), nil
}

func recordMissingFieldArgument(args []Value, index int) (string, error) {
	if len(args) <= index || args[index].Kind() == KindNull {
		return "Error", nil
	}
	return missingFieldPolicy(args[index])
}
