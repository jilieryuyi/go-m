package runtime

import "fmt"

// listTransformManyValue lazily flattens the lists returned by a collection
// transform. It keeps at most one outer item and one inner item pending.
func listTransformManyValue(source, collectionTransform, resultTransform Value, context *EvaluationContext) Value {
	outer, outerErr := NewListIterator(source, context)
	generator := &listGeneratorData{}
	if outerErr != nil {
		generator.next = func(*EvaluationContext, int64) (Value, bool, error) {
			return Value{}, false, fmt.Errorf("List.TransformMany source: %w", outerErr)
		}
		return Value{kind: KindList, listGenerator: generator}
	}

	var outerIndex int64
	var outerValue Value
	var haveOuter bool
	var inner *ListIterator
	var innerValue Value
	var haveInner bool

	generator.next = func(ctx *EvaluationContext, _ int64) (Value, bool, error) {
		for {
			if haveInner {
				result := innerValue
				if resultTransform.Kind() == KindFunction {
					transformed, err := invokeHostFunction(resultTransform, []Value{outerValue, innerValue}, ctx)
					if err != nil {
						return Value{}, false, fmt.Errorf("List.TransformMany result item %d: %w", outerIndex, err)
					}
					result = transformed
				}
				innerValue = Value{}
				haveInner = false
				return result, true, nil
			}

			if inner != nil {
				item, ok, err := inner.NextWithContext(ctx)
				if err != nil {
					return Value{}, false, fmt.Errorf("List.TransformMany collection item %d: %w", outerIndex, err)
				}
				if ok {
					innerValue = item
					haveInner = true
					continue
				}
				inner = nil
				outerValue = Value{}
			}

			if !haveOuter {
				item, ok, err := outer.NextWithContext(ctx)
				if err != nil {
					return Value{}, false, fmt.Errorf("List.TransformMany source item %d: %w", outerIndex, err)
				}
				if !ok {
					return Value{}, false, nil
				}
				outerValue = item
				haveOuter = true
			}

			collection, err := invokeHostFunction(collectionTransform, []Value{outerValue}, ctx)
			if err != nil {
				return Value{}, false, fmt.Errorf("List.TransformMany collection transform item %d: %w", outerIndex, err)
			}
			if collection.Kind() != KindList {
				return Value{}, false, fmt.Errorf("%w: List.TransformMany collection transform item %d must return a list", ErrTypeMismatch, outerIndex)
			}
			inner, err = NewListIterator(collection, ctx)
			if err != nil {
				return Value{}, false, fmt.Errorf("List.TransformMany collection item %d: %w", outerIndex, err)
			}
			haveOuter = false
			outerIndex++
		}
	}
	return Value{kind: KindList, listGenerator: generator}
}
