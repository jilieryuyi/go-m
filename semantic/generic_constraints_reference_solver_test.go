package semantic

import (
    "fmt"
    "math/rand"
    "reflect"
    "testing"
)

// referenceGenericConstraintReachability deliberately uses repeated full scans.
// It is intentionally simple and independent from the production worklist.
func referenceGenericConstraintReachability(size int, relations []GenericTypeRelation, seeds []string) map[string]Type {
    reached := make(map[string]bool, len(seeds))
    for _, seed := range seeds { reached[seed] = true }
    changed := true
    for changed {
        changed = false
        for _, relation := range relations {
            if reached[relation.Sub] && !reached[relation.Super] {
                reached[relation.Super] = true
                changed = true
            }
        }
    }
    result := make(map[string]Type)
    for index := 0; index < size; index++ {
        name := fmt.Sprintf("V%03d", index)
        if reached[name] { result[name] = primitive("number") }
    }
    return result
}

func TestGenericConstraintWorklistMatchesFullScanReferenceOnGeneratedGraphs(t *testing.T) {
    const size = 48
    for seed := int64(1); seed <= 40; seed++ {
        random := rand.New(rand.NewSource(seed))
        constraints := NewGenericConstraintSet()
        relations := make([]GenericTypeRelation, 0, size*3)
        for from := 0; from < size; from++ {
            for to := 0; to < size; to++ {
                if from == to || random.Intn(17) != 0 { continue }
                sub := fmt.Sprintf("V%03d", from)
                super := fmt.Sprintf("V%03d", to)
                relations = append(relations, GenericTypeRelation{Sub: sub, Super: super})
                if err := constraints.AddSubtypeRelation(sub, super); err != nil { t.Fatal(err) }
            }
        }
        seeds := make([]string, 0)
        for index := 0; index < size; index++ {
            if random.Intn(11) != 0 { continue }
            name := fmt.Sprintf("V%03d", index)
            seeds = append(seeds, name)
            if err := constraints.AddLowerBoundAt(name, primitive("number"), "generated.seed"); err != nil { t.Fatal(err) }
        }
        got, err := constraints.Solve()
        if err != nil { t.Fatalf("seed %d: Solve() error = %v", seed, err) }
        want := referenceGenericConstraintReachability(size, relations, seeds)
        if !reflect.DeepEqual(got, want) { t.Fatalf("seed %d: worklist result differs from full-scan reference\ngot: %#v\nwant: %#v", seed, got, want) }
    }
}

func TestGenericConstraintWorklistReferenceIncludesCyclesAndDisconnectedVertices(t *testing.T) {
    constraints := NewGenericConstraintSet()
    relations := [][2]string{{"V000", "V001"}, {"V001", "V002"}, {"V002", "V000"}, {"V002", "V003"}, {"V010", "V011"}}
    genericRelations := make([]GenericTypeRelation, 0, len(relations))
    for _, relation := range relations {
        genericRelations = append(genericRelations, GenericTypeRelation{Sub: relation[0], Super: relation[1]})
        if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil { t.Fatal(err) }
    }
    if err := constraints.AddLowerBoundAt("V000", primitive("number"), "seed"); err != nil { t.Fatal(err) }
    got, err := constraints.Solve()
    if err != nil { t.Fatal(err) }
    want := referenceGenericConstraintReachability(12, genericRelations, []string{"V000"})
    if !reflect.DeepEqual(got, want) { t.Fatalf("got %#v, want %#v", got, want) }
}