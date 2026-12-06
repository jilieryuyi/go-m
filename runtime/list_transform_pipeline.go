package runtime

import "fmt"

// listTransformPipeline stores consecutive List.Transform callbacks over one
// source. It is immutable after publication and is shared by fused wrappers.
type listTransformPipeline struct {
	source     Value
	transforms []Value
}

// listTransformPipelineValue builds one memoized generator for a transform
// chain. A failed stage remains pending, so retry resumes at that stage rather
// than re-running successful callbacks or advancing the source iterator.
func listTransformPipelineValue(source Value, transforms []Value) Value {
	copied := append([]Value(nil), transforms...)
	iterator, err := NewListIterator(source, nil)
	generator := &listGeneratorData{
		pipeline: &listTransformPipeline{
			source:     source,
			transforms: copied,
		},
	}
	if err != nil {
		generator.next = func(*EvaluationContext, int64) (Value, bool, error) {
			return Value{}, false, fmt.Errorf("List.Transform: %w", err)
		}
		return Value{kind: KindList, listGenerator: generator}
	}

	var sourceIndex int64
	var current Value
	var pending bool
	var stage int
	generator.next = func(context *EvaluationContext, _ int64) (Value, bool, error) {
		if !pending {
			item, ok, nextErr := iterator.NextWithContext(context)
			if nextErr != nil {
				return Value{}, false, fmt.Errorf("List.Transform source item %d: %w", sourceIndex, nextErr)
			}
			if !ok {
				return Value{}, false, nil
			}
			current = item
			pending = true
			stage = 0
		}

		for stage < len(copied) {
			result, callErr := invokeHostFunction(copied[stage], []Value{current}, context)
			if callErr != nil {
				return Value{}, false, fmt.Errorf("List.Transform stage %d item %d: %w", stage, sourceIndex, callErr)
			}
			current = result
			stage++
		}

		result := current
		current = Value{}
		pending = false
		stage = 0
		sourceIndex++
		return result, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}
}
