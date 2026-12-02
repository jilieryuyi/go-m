package runtime

import "fmt"

// listGenerate implements M's state-machine generator. It retains the current
// state and phase across failures so callers can retry a transiently interrupted
// read without skipping a state or invoking the initial function twice.
func listGenerate(arguments []Value, context *EvaluationContext) (Value, error) {
	if len(arguments) < 3 || len(arguments) > 4 { return Value{}, fmt.Errorf("List.Generate expects three required callbacks and an optional selector") }
	initial, condition, next := arguments[0], arguments[1], arguments[2]
	selector := NullValue()
	if len(arguments) > 3 { selector = arguments[3] }
	if initial.Kind() != KindFunction { return Value{}, fmt.Errorf("List.Generate initial: %w", ErrTypeMismatch) }
	if condition.Kind() != KindFunction { return Value{}, fmt.Errorf("List.Generate condition: %w", ErrTypeMismatch) }
	if next.Kind() != KindFunction { return Value{}, fmt.Errorf("List.Generate next: %w", ErrTypeMismatch) }
	if selector.Kind() != KindNull && selector.Kind() != KindFunction { return Value{}, fmt.Errorf("List.Generate selector: %w", ErrTypeMismatch) }
	var state Value
	initialized, advancePending, completed := false, false, false
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, index int64) (Value, bool, error) {
		if completed { return Value{}, false, nil }
		if callContext == nil { callContext = context }
		if !initialized {
			value, err := invokeHostFunction(initial, nil, callContext)
			if err != nil { return Value{}, false, fmt.Errorf("List.Generate initial: %w", err) }
			state, initialized = value, true
		}
		if advancePending {
			value, err := invokeHostFunction(next, []Value{state}, callContext)
			if err != nil { return Value{}, false, fmt.Errorf("List.Generate next after item %d: %w", index-1, err) }
			state, advancePending = value, false
		}
		keepValue, err := invokeHostFunction(condition, []Value{state}, callContext)
		if err != nil { return Value{}, false, fmt.Errorf("List.Generate condition at item %d: %w", index, err) }
		keep, ok := keepValue.Logical()
		if !ok { return Value{}, false, fmt.Errorf("List.Generate condition at item %d: %w: expected logical", index, ErrTypeMismatch) }
		if !keep { completed, state = true, Value{}; return Value{}, false, nil }
		output := state
		if selector.Kind() == KindFunction {
			output, err = invokeHostFunction(selector, []Value{state}, callContext)
			if err != nil { return Value{}, false, fmt.Errorf("List.Generate selector at item %d: %w", index, err) }
		}
		advancePending = true
		return output, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}
