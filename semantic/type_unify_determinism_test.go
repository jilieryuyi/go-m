package semantic

import "testing"

func TestSolveGenericSubstitutionConstraintsReportsInvalidAliasDeterministically(t *testing.T) {
    build := func() error {
        candidate := map[string]Type{
            "Z": {Kind: TypeVariable},
            "A": {Kind: TypeVariable},
        }
        return solveGenericSubstitutionConstraints(candidate, NewGenericConstraintSet())
    }
    for attempt := 0; attempt < 20; attempt++ {
        err := build()
        if err == nil { t.Fatal("expected unnamed type-variable alias to fail") }
        if got, want := err.Error(), `generic A resolves to an unnamed type variable`; got != want {
            t.Fatalf("attempt %d: error = %q, want %q", attempt, got, want)
        }
    }
}
