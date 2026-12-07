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
	selectorPending := false
	selectorResult := Value{}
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
		invokeCallback := func(function Value, argument *Value) (Value, error) {
			restore := callContext.deferPostCancellationForCallback()
			defer restore()
			if argument == nil {
				return invokeHostFunction(function, nil, callContext)
			}
			return invokeHostFunctionWithBudgetedArg(function, *argument, callContext, "List.Generate callback")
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
		if !initialized {
			initial, err := invokeCallback(args[0], nil)
			if err != nil {
				err = fmt.Errorf("List.Generate initial: %w", err)
				_, _, failure := fail(err)
				return Value{}, false, failure
			}
			// The callback completed successfully. Commit its result before
			// observing cancellation so retries do not repeat initial work.
			state = initial
			initialized = true
			if err := callContext.HostContext().Err(); err != nil {
				_, _, failure := fail(err)
				return Value{}, false, failure
			}
		}

		// A transition belongs to the demand for the next item, not the
		// demand for the item currently being returned. Keep it pending if
		// cancellation or a resource limit interrupts the callback.
		if advancePending {
			// A successful next callback is a state transition, even when its
			// consumer is canceled immediately after the callback returns. Commit
			// the new state before observing cancellation so a fresh consumer
			// resumes at condition/selector instead of invoking next twice.
			nextState, err := invokeCallback(args[2], &state)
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
			condition, err := invokeCallback(args[1], &state)
			if err != nil {
				err = fmt.Errorf("List.Generate condition: %w", err)
				_, _, failure := fail(err)
				return Value{}, false, failure
			}
			keepGoing, ok := condition.Logical()
			if !ok {
				_, _, failure := fail(fmt.Errorf("%w: List.Generate condition must return logical", ErrTypeMismatch))
				return Value{}, false, failure
			}
			if !keepGoing {
				// A successful false decision is terminal. Publish that decision
				// before surfacing cancellation so a retry observes EOF without
				// re-running the condition callback.
				finished = true
				state = Value{}
				if err := callContext.HostContext().Err(); err != nil {
					_, _, failure := fail(err)
					return Value{}, false, failure
				}
				return Value{}, false, nil
			}
			// Commit the decision before checking cancellation. A successful
			// condition must not be re-run merely because its consumer stopped.
			conditionAccepted = true
			if err := callContext.HostContext().Err(); err != nil {
				_, _, failure := fail(err)
				return Value{}, false, failure
			}
		}

		result := state
		if hasSelector {
			if selectorPending {
				result = selectorResult
			} else {
				selected, err := invokeCallback(selector, &state)
				if err != nil {
					err = fmt.Errorf("List.Generate selector: %w", err)
					_, _, failure := fail(err)
					return Value{}, false, failure
				}
				// Retain the successful projection across cancellation. It is
				// output for this state, not work to repeat on a later demand.
				selectorResult = selected
				selectorPending = true
				result = selected
				if err := callContext.HostContext().Err(); err != nil {
					_, _, failure := fail(err)
					return Value{}, false, failure
				}
			}
			selectorPending = false
			selectorResult = Value{}
		}
		conditionAccepted = false
		advancePending = true
		return result, true, nil
	}

	return Value{kind: KindList, listGenerator: generator}, nil
}
