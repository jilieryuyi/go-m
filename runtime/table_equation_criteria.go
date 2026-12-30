package runtime

import "fmt"

// matchingFunctionArity distinguishes the unary key-selector form from the
// binary logical-comparer form accepted by table equation criteria.
func matchingFunctionArity(value Value) (int, error) {
	callable, ok := value.Function()
	if !ok || callable == nil {
		return 0, fmt.Errorf("equationCriteria must be callable")
	}
	switch function := callable.(type) {
	case *NativeFunction:
		if function == nil { return 0, fmt.Errorf("equationCriteria must be callable") }
		arity := len(function.Parameters)
		if arity == 1 || arity == 2 { return arity, nil }
		return 0, fmt.Errorf("equationCriteria function must accept one key-selector argument or two comparer arguments; got %d", arity)
	case *Closure:
		if function == nil || function.Function() == nil {
			return 0, fmt.Errorf("equationCriteria must be callable")
		}
		arity := len(function.Function().Parameters)
		if arity == 1 || arity == 2 { return arity, nil }
		return 0, fmt.Errorf("equationCriteria function must accept one key-selector argument or two comparer arguments; got %d", arity)
	default:
		// Preserve the legacy host-Callable contract: custom callables without
		// an inspectable signature continue to be treated as binary comparers.
		return 2, nil
	}
}
