package runtime

import "fmt"

// recordLazyFunctions contains Record intrinsics whose optional arguments
// must not be evaluated unless their value is required.
func recordLazyFunctions() []*NativeFunction {
	return []*NativeFunction{
		{
			Name: "Record.FieldOrDefault",
			Parameters: []NativeParameter{
				{Name: "record"},
				{Name: "field"},
				{Name: "defaultValue", Optional: true},
			},
			Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
				record, err := arguments[0].Force(context)
				if err != nil {
					return Value{}, fmt.Errorf("Record.FieldOrDefault record: %w", err)
				}
				if record.Kind() != KindRecord {
					return Value{}, fmt.Errorf("%w: Record.FieldOrDefault record must be a record", ErrTypeMismatch)
				}

				field, err := arguments[1].Force(context)
				if err != nil {
					return Value{}, fmt.Errorf("Record.FieldOrDefault field: %w", err)
				}
				name, ok := field.Text()
				if !ok {
					return Value{}, fmt.Errorf("%w: Record.FieldOrDefault field must be text", ErrTypeMismatch)
				}

				value, found, err := record.FieldWithContext(name, context)
				if err != nil {
					return Value{}, err
				}
				if found {
					return value, nil
				}
				return arguments[2].Force(context)
			},
		},
	}
}
