package runtime

import "fmt"

// listGenerateValue implements M's List.Generate as a demand-driven state
// machine. The next-state callback is deliberately deferred until the
// consumer asks for the following item: asking for the first item must not
// evaluate a transition that is only needed for the second item.
func listGenerateValue(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 3 || len(args) > 4 {
		return Value{}, fmt.Errorf("List.Generate expects three or four arguments")
	}
	for index := 0; index < 3; index++ {
		if args[index].Kind() != KindFunction {
			return Value{}, fmt.Errorf("%w: List.Generate argument %d must be a function", ErrTypeMismatch, index+1)
		}
	}
	var selector Value
	hasSelector := len(args) == 4 && args[3].Kind() != KindNull
	if hasSelector {
		selector = args[3]
		if selector.Kind() != KindFunction {
			return Value{}, fmt.Errorf("%w: List.Generate selector must be a function or null", ErrTypeMismatch)
		}
	}
	if context == nil {
		context = NewEvaluationContext()
	}

	generator := &listGeneratorData{}
	var state Value
	initialized := false
	advancePending := false
	conditionAccepted := false
	finished := false

	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if finished {
			return Value{}, false, nil
		}
		if callContext == nil {
			callContext = context
		}
		if callContext == nil {
			callContext = NewEvaluationContext()
		}
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}

		fail := func(err error) (Value, bool, error) {
			if err == nil {
				return Value{}, false, nil
			}
			if isTransientEvaluationError(err) {
				return Value{}, false, err
			}
			finished = true
			state = Value{}
			return Value{}, false, err
		}
		invoke := func(function Value, parameters []Value, label string) (Value, error) {
			value, err := invokeHostFunction(function, parameters, callContext)
			if contextErr := callContext.HostContext().Err(); contextErr != nil {
				return Value{}, contextErr
			}
			if err != nil {
				return Value{}, fmt.Errorf("List.Generate %s: %w", label, err)
			}
			return value, nil
		}

		if !initialized {
			initial, err := invoke(args[0], nil, "initial")
			if err != nil {
				_, _, failure := fail(err)
				return Value{}, false, failure
			}
			state = initial
			initialized = true
		}

		// A transition belongs to the demand for the next item, not the
		// demand for the item currently being returned. Keep it pending if
		// cancellation or a resource limit interrupts the callback.
		if advancePending {
			// A successful next callback is a state transition, even when its
			// consumer is canceled immediately after the callback returns. Commit
			// the new state before observing cancellation so a fresh consumer
			// resumes at condition/selector instead of invoking next twice.
			nextState, err := invokeHostFunction(args[2], []Value{state}, callContext)
			if err != nil {
				err = fmt.Errorf("List.Generate next: %w", err)
				_, _, failure := fail(err)
				return Value{}, false, failure
			}
			state = nextState
			advancePending = false
			if err := callContext.HostContext().Err(); err != nil {
				_, _, failure := fail(err)
				return Value{}, false, failure
			}
		}

		if !conditionAccepted {
			condition, err := invoke(args[1], []Value{state}, "condition")
			if err != nil {
				_, _, failure := fail(err)
				return Value{}, false, failure
			}
			keepGoing, ok := condition.Logical()
			if !ok {
				_, _, failure := fail(fmt.Errorf("%w: List.Generate condition must return logical", ErrTypeMismatch))
				return Value{}, false, failure
			}
			if !keepGoing {
				finished = true
				state = Value{}
				return Value{}, false, nil
			}
			// Preserve a successful condition decision if selector evaluation
			// is interrupted. A retry resumes at selector rather than invoking
			// the condition callback a second time for the same state.
			conditionAccepted = true
		}

		result := state
		if hasSelector {
			var err error
			result, err = invoke(selector, []Value{state}, "selector")
			if err != nil {
				_, _, failure := fail(err)
				return Value{}, false, failure
			}
		}
		conditionAccepted = false
		advancePending = true
		return result, true, nil
	}

	return Value{kind: KindList, listGenerator: generator}, nil
}
