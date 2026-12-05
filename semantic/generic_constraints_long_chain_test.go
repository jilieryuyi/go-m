package semantic

import (
    "fmt"
    "testing"
)

func TestGenericConstraintWorklistCompactsLongPropagationQueue(t *testing.T) {
    const edgeCount = 1536
    constraints := NewGenericConstraintSet()
    if err := constraints.AddLowerBoundAt("V0000", primitive("number"), "root.argument"); err != nil { t.Fatal(err) }
	if err := constraints.AddUpperBoundAt(fmt.Sprintf("V%04d", edgeCount), primitive("number"), "result.annotation"); err != nil { t.Fatal(err) }
    for index := edgeCount - 1; index >= 0; index-- {
        sub := fmt.Sprintf("V%04d", index)
        super := fmt.Sprintf("V%04d", index+1)
        if err := constraints.AddSubtypeRelation(sub, super); err != nil { t.Fatal(err) }
    }
    solved, err := constraints.Solve()
    if err != nil { t.Fatalf("Solve() failed on a %d-edge chain: %v", edgeCount, err) }
    for _, index := range []int{0, 1, 1023, 1024, 1025, edgeCount} {
        name := fmt.Sprintf("V%04d", index)
        typ, ok := solved[name]
        if !ok { t.Fatalf("missing propagated result for %s", name) }
        if got, want := typ.String(), "number"; got != want { t.Fatalf("%s = %s, want %s", name, got, want) }
    }
}
