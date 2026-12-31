package runtime

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

// ErrValueTypeInferenceDepthLimit indicates that Type.ForValue encountered a value
// nested beyond the runtime inference safety limit.
var ErrValueTypeInferenceDepthLimit = errors.New("M value type inference depth limit exceeded")

const maxValueTypeInferenceDepth = 128

// typeConstructionStandardLibraryFunctions implements the structural Type.For*
// constructors. Descriptor records use the same [Type, Optional] shape emitted
// by Type.RecordFields and Type.FunctionParameters.
func typeConstructionStandardLibraryFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunction("Type.ForNullable", []string{"type"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			inner, ok := args[0].TypeInfo()
			if !ok {
				return Value{}, fmt.Errorf("Type.ForNullable: argument must be a type value")
			}
			return TypeValue(semantic.NullableType(inner)), nil
		}),
		stdlibFunction("Type.ForList", []string{"type"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			item, ok := args[0].TypeInfo()
			if !ok {
				return Value{}, fmt.Errorf("Type.ForList: argument must be a type value")
			}
			return TypeValue(semantic.Type{Kind: semantic.TypeList, Item: typePointer(item)}), nil
		}),
		stdlibFunction("Type.ForTable", []string{"type"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
			row, ok := args[0].TypeInfo()
			if !ok || row.Kind != semantic.TypeRecord {
				return Value{}, fmt.Errorf("Type.ForTable: argument must be a record type")
			}
			return TypeValue(semantic.Type{Kind: semantic.TypeTable, Row: typePointer(row)}), nil
		}),
		stdlibFunctionWithOptional("Type.ForRecord", []string{"fields", "open"}, []int{1}, func(args []Value, ctx *EvaluationContext) (Value, error) {
			fields, err := typeDescriptorFields(args[0], ctx, "Type.ForRecord")
			if err != nil {
				return Value{}, err
			}
			open := false
			if len(args) > 1 && args[1].Kind() != KindNull {
				var ok bool
				open, ok = args[1].Logical()
				if !ok {
					return Value{}, fmt.Errorf("Type.ForRecord: open must be logical or null")
				}
			}
			return TypeValue(semantic.Type{Kind: semantic.TypeRecord, Fields: fields, Open: open}), nil
		}),
		stdlibFunction("Type.ForFunction", []string{"parameters", "returnType"}, nil, func(args []Value, ctx *EvaluationContext) (Value, error) {
			parameters, err := typeDescriptorFields(args[0], ctx, "Type.ForFunction")
			if err != nil {
				return Value{}, err
			}
			returnType, ok := args[1].TypeInfo()
			if !ok {
				return Value{}, fmt.Errorf("Type.ForFunction: returnType must be a type value")
			}
			parameterBytes, sizeErr := typeDescriptorScratchBytes(len(parameters), 32)
			if sizeErr != nil {
				return Value{}, sizeErr
			}
			if err := ctx.consumeBytes(parameterBytes); err != nil {
				return Value{}, fmt.Errorf("Type.ForFunction parameter output: %w", err)
			}
			result := semantic.Type{Kind: semantic.TypeFunction, Return: typePointer(returnType)}
			for _, field := range parameters {
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, err
				}
				result.Parameters = append(result.Parameters, semantic.FunctionTypeParameter{Name: field.Name, Type: field.Type, Optional: field.Optional})
			}
			return TypeValue(result), nil
		}),
		stdlibFunction("Type.ForValue", []string{"value"}, nil, func(args []Value, ctx *EvaluationContext) (Value, error) {
			inferred, err := inferRuntimeValueType(args[0], ctx, 0)
			if err != nil {
				return Value{}, fmt.Errorf("Type.ForValue: %w", err)
			}
			return TypeValue(inferred), nil
		}),
	}
}

// typeDescriptorFields accepts either a bare type value or a descriptor record
// [Type = type ..., Optional = logical] for each named field.
func typeDescriptorFields(value Value, ctx *EvaluationContext, function string) ([]semantic.TypeField, error) {
	if !value.IsRecordLike() {
		return nil, fmt.Errorf("%s: argument must be a record", function)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	fields, err := value.FieldsWithContext(ctx)
	if err != nil {
		return nil, err
	}
	baseBytes, err := typeDescriptorScratchBytes(len(fields), 64)
	if err != nil {
		return nil, err
	}
	if err := ctx.consumeBytes(baseBytes); err != nil {
		return nil, fmt.Errorf("%s descriptor scratch: %w", function, err)
	}
	result := make([]semantic.TypeField, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		if err := ctx.HostContext().Err(); err != nil {
			return nil, err
		}
		if field.Name == "" {
			return nil, fmt.Errorf("%s: field name must not be empty", function)
		}
		if _, duplicate := seen[field.Name]; duplicate {
			return nil, fmt.Errorf("%s: duplicate field %q", function, field.Name)
		}
		seen[field.Name] = struct{}{}
		typeValue := field.Value
		optional := false
		if field.Value.IsRecordLike() {
			descriptorFields, descriptorErr := field.Value.FieldsWithContext(ctx)
			if descriptorErr != nil {
				return nil, fmt.Errorf("%s field %q: %w", function, field.Name, descriptorErr)
			}
			descriptorBytes, sizeErr := typeDescriptorScratchBytes(len(descriptorFields), 32)
			if sizeErr != nil {
				return nil, sizeErr
			}
			if err := ctx.consumeBytes(descriptorBytes); err != nil {
				return nil, fmt.Errorf("%s field %q descriptor scratch: %w", function, field.Name, err)
			}
			descriptorNames := make(map[string]struct{}, len(descriptorFields))
			for _, descriptorField := range descriptorFields {
				if err := ctx.HostContext().Err(); err != nil {
					return nil, err
				}
				if _, duplicate := descriptorNames[descriptorField.Name]; duplicate {
					return nil, fmt.Errorf("%s field %q: duplicate descriptor field %q", function, field.Name, descriptorField.Name)
				}
				descriptorNames[descriptorField.Name] = struct{}{}
				if descriptorField.Name != "Type" && descriptorField.Name != "Optional" {
					return nil, fmt.Errorf("%s field %q: unknown descriptor field %q", function, field.Name, descriptorField.Name)
				}
			}
			descriptorType, found, fieldErr := field.Value.FieldWithContext("Type", ctx)
			if fieldErr != nil {
				return nil, fmt.Errorf("%s field %q: %w", function, field.Name, fieldErr)
			}
			if !found {
				return nil, fmt.Errorf("%s field %q: descriptor is missing Type", function, field.Name)
			}
			typeValue = descriptorType
			if optionalValue, hasOptional, optionalErr := field.Value.FieldWithContext("Optional", ctx); optionalErr != nil {
				return nil, fmt.Errorf("%s field %q: %w", function, field.Name, optionalErr)
			} else if hasOptional {
				var ok bool
				optional, ok = optionalValue.Logical()
				if !ok {
					return nil, fmt.Errorf("%s field %q: Optional must be logical", function, field.Name)
				}
			}
		}
		typeInfo, ok := typeValue.TypeInfo()
		if !ok {
			return nil, fmt.Errorf("%s field %q: expected a type value or [Type, Optional] descriptor", function, field.Name)
		}
		result = append(result, semantic.TypeField{Name: field.Name, Type: typeInfo, Optional: optional})
	}
	return result, nil
}

func inferRuntimeValueType(value Value, ctx *EvaluationContext, depth int) (semantic.Type, error) {
	if depth > maxValueTypeInferenceDepth {
		return semantic.UnknownType(), ErrValueTypeInferenceDepthLimit
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	if err := ctx.HostContext().Err(); err != nil {
		return semantic.UnknownType(), err
	}
	if declared, ok := value.DeclaredType(); ok {
		return declared, nil
	}
	switch value.Kind() {
	case KindInvalid:
		return semantic.UnknownType(), nil
	case KindNull:
		return semantic.Type{Kind: semantic.TypeNull}, nil
	case KindLogical:
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "logical"}, nil
	case KindNumber:
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}, nil
	case KindText:
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}, nil
	case KindTemporal:
		temporal, _ := value.Temporal()
		name := map[TemporalKind]string{TemporalDate: "date", TemporalTime: "time", TemporalDateTime: "datetime", TemporalDateTimeZone: "datetimezone"}[temporal.Kind()]
		return semantic.Type{Kind: semantic.TypePrimitive, Name: name}, nil
	case KindDuration:
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "duration"}, nil
	case KindType:
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "type"}, nil
	case KindFunction:
		// P10-2075 expects opaque callables to infer as the kind-only
		// `function` primitive. A structural function signature would have to
		// invent parameter names and domains the value never declared.
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "function"}, nil
	case KindError:
		return semantic.AnyType(), nil
	case KindList:
		// Stream each item once. In particular, do not call ListLength first:
		// determining a generated list's length would force the generator and
		// then a second indexed pass would revisit every cached item.
		iterator, err := NewListIterator(value, ctx)
		if err != nil {
			return semantic.UnknownType(), err
		}
		defer iterator.Close()
		itemType := semantic.UnknownType()
		haveItem := false
		for {
			if err := ctx.HostContext().Err(); err != nil {
				return semantic.UnknownType(), err
			}
			item, ok, nextErr := iterator.NextWithContext(ctx)
			if nextErr != nil {
				return semantic.UnknownType(), nextErr
			}
			if !ok {
				break
			}
			current, inferErr := inferRuntimeValueType(item, ctx, depth+1)
			if inferErr != nil {
				return semantic.UnknownType(), inferErr
			}
			if !haveItem {
				itemType, haveItem = current, true
				continue
			}
			itemType, inferErr = mergeInferredTypesWithContext(itemType, current, ctx)
			if inferErr != nil {
				return semantic.UnknownType(), inferErr
			}
		}
		if !haveItem {
			itemType = semantic.UnknownType()
		}
		return semantic.Type{Kind: semantic.TypeList, Item: typePointer(itemType)}, nil
	case KindRecord, KindEmbeddedDocument:
		fields, err := value.FieldsWithContext(ctx)
		if err != nil {
			return semantic.UnknownType(), err
		}
		scratchBytes, err := valueTypeInferenceScratchBytes(len(fields))
		if err != nil {
			return semantic.UnknownType(), err
		}
		if err := ctx.consumeBytes(scratchBytes); err != nil {
			return semantic.UnknownType(), fmt.Errorf("record type inference scratch: %w", err)
		}
		result := semantic.Type{Kind: semantic.TypeRecord}
		seenFields := make(map[string]struct{}, len(fields))
		for _, field := range fields {
			if err := ctx.HostContext().Err(); err != nil {
				return semantic.UnknownType(), err
			}
			if _, duplicate := seenFields[field.Name]; duplicate {
				return semantic.UnknownType(), fmt.Errorf("record contains duplicate field %q", field.Name)
			}
			seenFields[field.Name] = struct{}{}
			fieldType, typeErr := inferRuntimeValueType(field.Value, ctx, depth+1)
			if typeErr != nil {
				return semantic.UnknownType(), fmt.Errorf("field %q: %w", field.Name, typeErr)
			}
			result.Fields = append(result.Fields, semantic.TypeField{Name: field.Name, Type: fieldType})
		}
		return result, nil
	case KindTable:
		table, ok := value.Table()
		if !ok || table == nil {
			return semantic.UnknownType(), nil
		}
		// Table snapshots are immutable; inspect the backing schema to avoid
		// allocating an unaccounted copy through Columns().
		columns := table.columns
		scratchBytes, err := valueTypeInferenceScratchBytes(len(columns))
		if err != nil {
			return semantic.UnknownType(), err
		}
		if err := ctx.consumeBytes(scratchBytes); err != nil {
			return semantic.UnknownType(), fmt.Errorf("table type inference scratch: %w", err)
		}
		row := semantic.Type{Kind: semantic.TypeRecord}
		seenColumns := make(map[string]struct{}, len(columns))
		for _, column := range columns {
			if err := ctx.HostContext().Err(); err != nil {
				return semantic.UnknownType(), err
			}
			if _, duplicate := seenColumns[column.Name]; duplicate {
				return semantic.UnknownType(), fmt.Errorf("table contains duplicate column %q", column.Name)
			}
			seenColumns[column.Name] = struct{}{}
			columnType := semantic.UnknownType()
			if column.Type != nil {
				columnType = *column.Type
			} else {
				columnType = semanticTypeFromName(column.TypeName)
			}
			row.Fields = append(row.Fields, semantic.TypeField{Name: column.Name, Type: columnType, Optional: column.Optional})
		}
		return semantic.Type{Kind: semantic.TypeTable, Row: typePointer(row)}, nil
	default:
		return semantic.UnknownType(), nil
	}
}

// typeDescriptorScratchBytes estimates the temporary lookup entries and
// output slots allocated while decoding Type.ForRecord/Type.ForFunction
// descriptors. Keep the multiplier explicit so budget behavior is testable.
func typeDescriptorScratchBytes(fields int, bytesPerField int64) (int64, error) {
	if fields < 0 || bytesPerField < 0 {
		return 0, fmt.Errorf("type descriptor scratch size must not be negative")
	}
	if bytesPerField != 0 && int64(fields) > (int64(1<<63-1))/bytesPerField {
		return 0, fmt.Errorf("type descriptor scratch size overflow")
	}
	return int64(fields) * bytesPerField, nil
}

// valueTypeInferenceScratchBytes accounts for the per-field lookup index and
// output type-field slot built by record and table inference.
func valueTypeInferenceScratchBytes(fields int) (int64, error) {
	const bytesPerField int64 = 48
	if fields < 0 || int64(fields) > (int64(1<<63-1))/bytesPerField {
		return 0, fmt.Errorf("value type inference scratch size overflow")
	}
	return int64(fields) * bytesPerField, nil
}

// mergeInferredTypesWithContext reserves a conservative scratch budget for
// the semantic merge worklist and its structural record plans before invoking
// the context-free semantic operation.
func mergeInferredTypesWithContext(left, right semantic.Type, ctx *EvaluationContext) (semantic.Type, error) {
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	// Identical primitive types merge without structural scratch growth.
	if left.Kind == semantic.TypePrimitive && right.Kind == semantic.TypePrimitive && left.Name == right.Name {
		if err := ctx.HostContext().Err(); err != nil {
			return semantic.UnknownType(), err
		}
		return left, nil
	}
	bytes, work, err := inferredTypeMergeResources(left, right, ctx)
	if err != nil {
		return semantic.UnknownType(), err
	}
	if err := ctx.consumeWorkAndBytes(work, bytes); err != nil {
		return semantic.UnknownType(), fmt.Errorf("type merge resources: %w", err)
	}
	if err := ctx.HostContext().Err(); err != nil {
		return semantic.UnknownType(), err
	}
	return semantic.MergeTypes(left, right), nil
}

// inferredTypeMergeResources accounts for its own traversal allocations and
// work incrementally, then returns the separate reservation required by the
// semantic merge. Estimator storage and traversal are charged before growth.
func inferredTypeMergeResources(left, right semantic.Type, ctx *EvaluationContext) (bytes, work int64, err error) {
	const (
		stackEntryBytes     int64 = 32
		seenEntryBytes      int64 = 48
		initialScratchBytes int64 = 192
		maxInt64            int64 = 1<<63 - 1
	)
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	if err := ctx.consumeWorkAndBytes(0, initialScratchBytes); err != nil {
		return 0, 0, fmt.Errorf("type merge estimator scratch: %w", err)
	}
	stack := make([]semantic.Type, 0, 2)
	stack = append(stack, left, right)
	seen := make(map[*semantic.Type]struct{})
	var nodes, slots int64
	push := func(typ semantic.Type) error {
		if err := ctx.consumeWorkAndBytes(0, stackEntryBytes); err != nil {
			return err
		}
		stack = append(stack, typ)
		return nil
	}
	for len(stack) > 0 {
		if err := ctx.HostContext().Err(); err != nil {
			return 0, 0, err
		}
		if err := ctx.consumeWorkAndBytes(1, 0); err != nil {
			return 0, 0, fmt.Errorf("type merge estimator traversal: %w", err)
		}
		last := len(stack) - 1
		typ := stack[last]
		stack = stack[:last]
		nodes++
		if nodes > maxInt64/96 {
			return 0, 0, fmt.Errorf("type merge resource size overflow")
		}
		if err := pushPointerChild(typ.Item, seen, push, ctx, seenEntryBytes); err != nil {
			return 0, 0, err
		}
		if err := pushPointerChild(typ.Row, seen, push, ctx, seenEntryBytes); err != nil {
			return 0, 0, err
		}
		if err := pushPointerChild(typ.Return, seen, push, ctx, seenEntryBytes); err != nil {
			return 0, 0, err
		}
		fieldSlots, parameterSlots := int64(len(typ.Fields)), int64(len(typ.Parameters))
		if fieldSlots > maxInt64-slots || parameterSlots > maxInt64-slots-fieldSlots {
			return 0, 0, fmt.Errorf("type merge resource size overflow")
		}
		slots += fieldSlots + parameterSlots
		if slots > maxInt64/48 {
			return 0, 0, fmt.Errorf("type merge resource size overflow")
		}
		for _, field := range typ.Fields {
			if err := push(field.Type); err != nil {
				return 0, 0, fmt.Errorf("type merge estimator stack: %w", err)
			}
		}
		for _, parameter := range typ.Parameters {
			if err := push(parameter.Type); err != nil {
				return 0, 0, fmt.Errorf("type merge estimator stack: %w", err)
			}
		}
	}
	if nodes*96 > maxInt64-slots*48 {
		return 0, 0, fmt.Errorf("type merge resource size overflow")
	}
	bytes = nodes*96 + slots*48
	logFactor := int64(1)
	for n := slots + 1; n > 1; n = (n + 1) / 2 {
		logFactor++
	}
	if slots > 0 && logFactor > (maxInt64-nodes)/slots {
		return 0, 0, fmt.Errorf("type merge work estimate overflow")
	}
	work = nodes + slots*logFactor
	return bytes, work, nil
}

func pushPointerChild(child *semantic.Type, seen map[*semantic.Type]struct{}, push func(semantic.Type) error, ctx *EvaluationContext, entryBytes int64) error {
	if child == nil {
		return nil
	}
	if _, exists := seen[child]; exists {
		return nil
	}
	if err := ctx.consumeWorkAndBytes(0, entryBytes); err != nil {
		return fmt.Errorf("type merge estimator index: %w", err)
	}
	seen[child] = struct{}{}
	if err := push(*child); err != nil {
		return fmt.Errorf("type merge estimator stack: %w", err)
	}
	return nil
}

// mergeInferredTypes uses the same canonical common-supertype rules as table
// schema inference. Keeping one implementation prevents list inference from
// producing nested nullable wrappers (for example any??) when heterogeneous
// nullable elements are encountered.
func mergeInferredTypes(left, right semantic.Type) semantic.Type {
	return mergeSemanticTypes(left, right)
}

// semanticTypeFromName converts a table schema's textual type label into the
// normalized semantic type used by the runtime. Unknown labels stay unknown.
func semanticTypeFromName(name string) semantic.Type {
	name = strings.ToLower(strings.TrimSpace(name))
	// Type.String uses the postfix form (number?) while older schema callers
	// may still provide the descriptive "nullable number" spelling.
	if strings.HasSuffix(name, "?") {
		inner := semanticTypeFromName(strings.TrimSpace(strings.TrimSuffix(name, "?")))
		if inner.Kind == semantic.TypeAny || inner.Kind == semantic.TypeUnknown {
			return inner
		}
		return semantic.NullableType(inner)
	}
	if strings.HasPrefix(name, "nullable ") {
		inner := semanticTypeFromName(strings.TrimSpace(strings.TrimPrefix(name, "nullable ")))
		return semantic.NullableType(inner)
	}
	switch name {
	case "any":
		return semantic.AnyType()
	case "null":
		return semantic.Type{Kind: semantic.TypeNull}
	case "unknown", "":
		return semantic.UnknownType()
	case "logical", "number", "text", "date", "time", "datetime", "datetimezone", "duration", "binary", "function", "type":
		return semantic.Type{Kind: semantic.TypePrimitive, Name: name}
	default:
		return semantic.UnknownType()
	}
}

// typePointer creates the pointer-shaped nested semantic type descriptors.
func typePointer(value semantic.Type) *semantic.Type {
	return &value
}
