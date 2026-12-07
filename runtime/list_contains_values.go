package runtime

import "fmt"

// listContainsValuesValue checks whether all or any requested values occur in
// a source list. Both dimensions are traversed lazily and preserve M equality.
func listContainsValuesValue(list, values Value, context *EvaluationContext, all bool) (Value, error) {
	name := "List.ContainsAny"
	if all { name = "List.ContainsAll" }
	if list.Kind() != KindList { return Value{}, fmt.Errorf("%s list: %w", name, ErrTypeMismatch) }
	if values.Kind() != KindList { return Value{}, fmt.Errorf("%s values: %w", name, ErrTypeMismatch) }
	if context == nil { context = NewEvaluationContext() }
	requested, err := NewListIterator(values, context)
	if err != nil { return Value{}, fmt.Errorf("%s values: %w", name, err) }
	defer requested.Close()
	for index := int64(0); ; index++ {
		value, ok, nextErr := requested.NextWithContext(context)
		if nextErr != nil { return Value{}, fmt.Errorf("%s values item %d: %w", name, index, nextErr) }
		if !ok { return LogicalValue(all), nil }
		_, found, findErr := listFindFirst(list, value, context, name)
		if findErr != nil { return Value{}, fmt.Errorf("%s values item %d: %w", name, index, findErr) }
		if all && !found { return LogicalValue(false), nil }
		if !all && found { return LogicalValue(true), nil }
	}
}
