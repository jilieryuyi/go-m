package semantic

type typeCompositionPair struct {
	left  Type
	right Type
}

type typeCompositionPlan func(Type, Type) (*Type, []typeCompositionPair, func([]Type) Type)

type typeCompositionFrame struct {
	pair        typeCompositionPair
	initialized bool
	children    []typeCompositionPair
	results     []Type
	nextChild   int
	build       func([]Type) Type
}

// runTypeComposition is the shared post-order evaluator used by both meet
// (GLB) and join (LUB). Operation-specific semantics live in the prepare
// callback; traversal, result propagation and stack management live here.
func runTypeComposition(left, right Type, prepare typeCompositionPlan, fallback Type) Type {
	stack := []typeCompositionFrame{{pair: typeCompositionPair{left: left, right: right}}}
	var completed Type
	hasCompleted := false

	for len(stack) > 0 {
		last := len(stack) - 1
		frame := &stack[last]
		if !frame.initialized {
			immediate, children, build := prepare(frame.pair.left, frame.pair.right)
			frame.initialized = true
			if immediate != nil {
				completed = *immediate
				stack = stack[:last]
				hasCompleted = true
			} else {
				frame.children = children
				frame.results = make([]Type, 0, len(children))
				frame.build = build
			}
		} else if frame.nextChild < len(frame.children) {
			child := frame.children[frame.nextChild]
			frame.nextChild++
			stack = append(stack, typeCompositionFrame{pair: child})
			hasCompleted = false
			continue
		} else {
			completed = frame.build(frame.results)
			stack = stack[:last]
			hasCompleted = true
		}

		if hasCompleted {
			if len(stack) == 0 {
				return completed
			}
			parent := &stack[len(stack)-1]
			parent.results = append(parent.results, completed)
			hasCompleted = false
		}
	}
	return fallback
}
