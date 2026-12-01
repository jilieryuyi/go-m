package runtime

import "fmt"

func errorStandardLibraryFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunctionWithOptional("Error.Record", []string{"reason", "message", "detail"}, []int{2}, func(args []Value, _ *EvaluationContext) (Value, error) {
			reason, ok := args[0].Text()
			if !ok {
				return Value{}, fmt.Errorf("Error.Record: reason must be text")
			}
			message, ok := args[1].Text()
			if !ok {
				return Value{}, fmt.Errorf("Error.Record: message must be text")
			}
			fields := []RecordField{
				{Name: "Reason", Value: TextValue(reason)},
				{Name: "Message", Value: TextValue(message)},
			}
			if len(args) > 2 {
				fields = append(fields, RecordField{Name: "Detail", Value: args[2]})
			}
			return RecordValue(fields...)
		}),
		stdlibFunction("Error.Reason", []string{"error"}, nil, func(args []Value, context *EvaluationContext) (Value, error) {
			return errorRecordField(args[0], "Reason", context, true)
		}),
		stdlibFunction("Error.Message", []string{"error"}, nil, func(args []Value, context *EvaluationContext) (Value, error) {
			return errorRecordField(args[0], "Message", context, true)
		}),
		stdlibFunction("Error.Detail", []string{"error"}, nil, func(args []Value, context *EvaluationContext) (Value, error) {
			return errorRecordField(args[0], "Detail", context, false)
		}),
	}
}

func errorRecordField(record Value, name string, context *EvaluationContext, required bool) (Value, error) {
	if record.Kind() != KindRecord {
		return Value{}, fmt.Errorf("Error.%s: argument must be a record", name)
	}
	value, found, err := record.FieldWithContext(name, context)
	if err != nil {
		return Value{}, err
	}
	if !found {
		if required {
			return Value{}, fmt.Errorf("Error.%s: field %q is missing", name, name)
		}
		return NullValue(), nil
	}
	if (name == "Reason" || name == "Message") && value.Kind() != KindText {
		return Value{}, fmt.Errorf("Error.%s: field %q must be text", name, name)
	}
	return value, nil
}
