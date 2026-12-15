package semantic

import (
    "errors"
    "fmt"
    "testing"
)

func TestZZDebugRoutes(t *testing.T) {
    cases := []struct{name string; build func() *GenericConstraintSet}{
        {"chain", func() *GenericConstraintSet {
            c := NewGenericConstraintSet()
            c.AddLowerBoundAt("A", primitive("number"), "argument.value")
            c.AddLowerBoundAt("A", NullableType(primitive("number")), "argument.optional")
            c.AddUpperBoundAt("C", primitive("number"), "declared.result")
            c.AddSubtypeRelation("A", "B"); c.AddSubtypeRelation("B", "C")
            return c
        }},
        {"bidir", func() *GenericConstraintSet {
            c := NewGenericConstraintSet()
            c.AddLowerBoundAt("A", primitive("number"), "argument.value")
            c.AddUpperBoundAt("C", primitive("text"), "declared.result")
            c.AddSubtypeRelation("A", "B"); c.AddSubtypeRelation("B", "C")
            return c
        }},
        {"shortest", func() *GenericConstraintSet {
            c := NewGenericConstraintSet()
            c.AddLowerBoundAt("A", primitive("number"), "argument.value")
            c.AddUpperBoundAt("D", primitive("text"), "declared.result")
            for _, r := range [][2]string{{"A","B"},{"B","D"},{"A","C"},{"C","D"}} { c.AddSubtypeRelation(r[0], r[1]) }
            return c
        }},
        {"diamond", func() *GenericConstraintSet {
            c := NewGenericConstraintSet()
            c.AddLowerBoundAt("A", primitive("number"), "argument.left")
            c.AddLowerBoundAt("B", primitive("number"), "argument.right")
            c.AddSubtypeRelation("A","C"); c.AddSubtypeRelation("B","C")
            c.AddUpperBoundAt("C", primitive("text"), "declared.result")
            return c
        }},
        {"infer", func() *GenericConstraintSet {
            c := NewGenericConstraintSet()
            c.AddSubtypeRelation("T","U"); c.AddSubtypeRelation("U","V")
            c.AddLowerBoundAt("T", primitive("number"), "parameter.source.payload")
            c.AddUpperBoundAt("V", primitive("text"), "return.limit")
            return c
        }},
    }
    for _, tc := range cases {
        _, err := tc.build().Solve()
        var ce *GenericConstraintError
        if errors.As(err, &ce) {
            fmt.Printf("%s: var=%s first=%s second=%s fp=%q sp=%q fpath=%q spath=%q mismatch=%q\n", tc.name, ce.Variable, ce.First.String(), ce.Second.String(), ce.FirstPropagation, ce.SecondPropagation, ce.FirstPath, ce.SecondPath, ce.MismatchPath)
        } else { fmt.Printf("%s: err=%v\n", tc.name, err) }
    }
}
