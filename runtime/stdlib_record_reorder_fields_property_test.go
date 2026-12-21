package runtime

import (
	"fmt"
	"sort"
	"testing"
)

func TestRecordReorderFieldsDeterministicDifferential(t *testing.T) {
	// Exercise sparse, reverse, and mixed existing/missing requests across
	// different record sizes. The oracle models the documented M behavior:
	// sort destination slots, but retain requested fields in request order.
	for count := 0; count <= 48; count++ {
		fields := make([]LazyRecordField, count)
		original := make([]string, count)
		for i := range fields {
			name := fmt.Sprintf("field_%02d", i)
			original[i] = name
			value := i
			fields[i] = LazyRecordField{
				Name: name,
				Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					return NumberFromInt64(int64(value)), nil
				}),
			}
		}

		requests := make([]string, 0, count+2)
		for i := count - 1; i >= 0; i-- {
			if (i+count)%3 != 1 {
				requests = append(requests, original[i])
			}
			if i == count/2 {
				requests = append(requests, "missing_mid")
			}
		}
		requests = append(requests, "missing_tail")

		for _, policy := range []string{"Error", "Ignore", "UseNull"} {
			t.Run(fmt.Sprintf("fields_%02d/%s", count, policy), func(t *testing.T) {
				requestValues := make([]Value, len(requests))
				for i, name := range requests {
					requestValues[i] = TextValue(name)
				}
				result, err := reorderRecordFields([]Value{
					lazyRecordValue(fields),
					ListValue(requestValues...),
					TextValue(policy),
				}, NewEvaluationContext())

				hasMissing := false
				for _, name := range requests {
					found := false
					for _, fieldName := range original {
						if fieldName == name {
							found = true
							break
						}
					}
					if !found {
						hasMissing = true
						break
					}
				}
				if policy == "Error" && hasMissing {
					if err == nil {
						t.Fatal("expected missing-field error")
					}
					return
				}
				if err != nil {
					t.Fatalf("ReorderFields: %v", err)
				}

				expected := append([]string(nil), original...)
				positions := make([]int, 0, len(requests))
				ordered := make([]string, 0, len(requests))
				for _, name := range requests {
					position := -1
					for i, fieldName := range original {
						if fieldName == name {
							position = i
							break
						}
					}
					if position < 0 {
						if policy == "Ignore" {
							continue
						}
						positions = append(positions, count+len(ordered))
						ordered = append(ordered, name)
						continue
					}
					positions = append(positions, position)
					ordered = append(ordered, name)
				}
				sort.Ints(positions)
				for i, position := range positions {
					if position < len(expected) {
						expected[position] = ordered[i]
					} else {
						expected = append(expected, ordered[i])
					}
				}

				backing, ok := result.recordBackingValue()
				if !ok || backing.lazyFields == nil {
					t.Fatal("result is not a lazy record")
				}
				if len(backing.lazyFields) != len(expected) {
					t.Fatalf("field count = %d, want %d", len(backing.lazyFields), len(expected))
				}
				for i, want := range expected {
					if got := backing.lazyFields[i].Name; got != want {
						t.Fatalf("field %d = %q, want %q; requests=%v", i, got, want, requests)
					}
				}
			})
		}
	}
}


func TestRecordReorderFieldsRejectsMissingArgumentsWithoutPanic(t *testing.T) {
	for _, args := range [][]Value{
		nil,
		{lazyRecordValue(nil)},
	} {
		if _, err := reorderRecordFields(args, NewEvaluationContext()); err == nil {
			t.Fatalf("ReorderFields(%d args) returned nil error", len(args))
		}
	}
}


func TestRecordOperationsRejectMissingArgumentsWithoutPanic(t *testing.T) {
	tests := []struct {
		name string
		call func([]Value) (Value, error)
	}{
		{"TransformFields", func(args []Value) (Value, error) { return transformRecordFields(args, NewEvaluationContext()) }},
		{"FromList", func(args []Value) (Value, error) { return recordFromList(args, NewEvaluationContext()) }},
		{"FieldCount", func(args []Value) (Value, error) { return recordFieldCount(args, NewEvaluationContext()) }},
		{"FieldNames", func(args []Value) (Value, error) {
			names, err := recordFieldNames(args, NewEvaluationContext())
			if err != nil {
				return Value{}, err
			}
			return listValueOwned(names), nil
		}},
		{"HasFields", func(args []Value) (Value, error) { return recordHasFieldsValue(args, NewEvaluationContext()) }},
		{"FieldValues", func(args []Value) (Value, error) { return recordFieldValues(args, NewEvaluationContext()) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := test.call(nil); err == nil {
				t.Fatal("missing arguments returned nil error")
			}
		})
	}
}
