package semantic

import (
	"errors"
	"testing"
)

func TestDebugRoutes(t *testing.T) {
	cases := []struct {
		name      string
		lower     Type
		upper     Type
		relations [][2]string
	}{
		{"chain number/number", primitive("number"), primitive("number"), [][2]string{{"A", "B"}, {"B", "C"}}},
		{"chain number/text", primitive("number"), primitive("text"), [][2]string{{"A", "B"}, {"B", "C"}}},
		{"diamond", primitive("number"), primitive("text"), [][2]string{{"A", "B"}, {"B", "D"}, {"A", "C"}, {"C", "D"}}},
	}
	for _, tc := range cases {
		c := NewGenericConstraintSet()
		_ = c.AddLowerBoundAt("A", tc.lower, "argument.value")
		if tc.name == "chain number/number" {
			_ = c.AddLowerBoundAt("A", NullableType(primitive("number")), "argument.optional")
		}
		upperVar := "C"
		if tc.name == "diamond" {
			upperVar = "D"
		}
		_ = c.AddUpperBoundAt(upperVar, tc.upper, "declared.result")
		for _, rel := range tc.relations {
			_ = c.AddSubtypeRelation(rel[0], rel[1])
		}
		_, err := c.Solve()
		var ce *GenericConstraintError
		if errors.As(err, &ce) {
			t.Logf("%s: var=%s first=%s(%s) second=%s(%s) lowerRoute=%q upperRoute=%q", tc.name, ce.Variable, ce.First, ce.FirstPath, ce.Second, ce.SecondPath, ce.FirstPropagation, ce.SecondPropagation)
		} else {
			t.Logf("%s: no error %v", tc.name, err)
		}
	}
}
