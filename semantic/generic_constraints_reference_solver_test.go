package semantic

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strings"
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
func TestGenericConstraintUpperWorklistMatchesReverseReachability(t *testing.T) {
    const size = 36
    for seed := int64(101); seed < 131; seed++ {
        random := rand.New(rand.NewSource(seed))
        constraints := NewGenericConstraintSet()
        reverse := make([][]int, size)
        for from := 0; from < size; from++ {
            for to := 0; to < size; to++ {
                if from == to || random.Intn(19) != 0 { continue }
                sub := fmt.Sprintf("V%03d", from)
                super := fmt.Sprintf("V%03d", to)
                reverse[to] = append(reverse[to], from)
                if err := constraints.AddSubtypeRelation(sub, super); err != nil { t.Fatal(err) }
            }
        }
        target := random.Intn(size)
        targetName := fmt.Sprintf("V%03d", target)
        if err := constraints.AddUpperBoundAt(targetName, primitive("text"), "generated.upper"); err != nil { t.Fatal(err) }
        for index := 0; index < size; index++ {
            name := fmt.Sprintf("V%03d", index)
            if err := constraints.AddLowerBoundAt(name, primitive("number"), "generated.lower"); err != nil { t.Fatal(err) }
        }
        reachesTarget := make([]bool, size)
        queue := []int{target}
        reachesTarget[target] = true
        for cursor := 0; cursor < len(queue); cursor++ {
            for _, previous := range reverse[queue[cursor]] {
                if !reachesTarget[previous] { reachesTarget[previous] = true; queue = append(queue, previous) }
            }
        }
        expected := ""
        for index, reachable := range reachesTarget {
            if reachable { expected = fmt.Sprintf("V%03d", index); break }
        }
        _, err := constraints.Solve()
        var constraintErr *GenericConstraintError
        if !errors.As(err, &constraintErr) { t.Fatalf("seed %d: error = %v, want generic conflict", seed, err) }
        if constraintErr.Variable != expected { t.Fatalf("seed %d: conflict variable = %s, want %s", seed, constraintErr.Variable, expected) }
    }
}

// referenceGenericConstraintFixedPoint computes lower and upper reachability
// independently with repeated whole-edge scans. It intentionally does not use
// the production solver's worklist or adjacency index.
func referenceGenericConstraintFixedPoint(size int, relations []GenericTypeRelation, lowerSeed, upperSeed string) (map[string]bool, map[string]bool) {
	lower := map[string]bool{lowerSeed: true}
	upper := map[string]bool{upperSeed: true}
	changed := true
	for changed {
		changed = false
		for _, relation := range relations {
			if lower[relation.Sub] && !lower[relation.Super] {
				lower[relation.Super] = true
				changed = true
			}
			if upper[relation.Super] && !upper[relation.Sub] {
				upper[relation.Sub] = true
				changed = true
			}
		}
	}
	return lower, upper
}

func TestGenericConstraintBidirectionalWorklistMatchesGeneratedCyclicReferenceGraphs(t *testing.T) {
	const size = 24
	for seed := int64(201); seed <= 260; seed++ {
		random := rand.New(rand.NewSource(seed))
		relations := make([]GenericTypeRelation, 0, size*2)
		// Three guaranteed strongly connected components ensure the generated
		// cases exercise cycles even when the random cross-component edges are
		// sparse. Additional edges make reachability vary between seeds.
		for component := 0; component < 3; component++ {
			start := component * 8
			for offset := 0; offset < 8; offset++ {
				from := start + offset
				to := start + (offset+1)%8
				relations = append(relations, GenericTypeRelation{
					Sub: fmt.Sprintf("V%03d", from), Super: fmt.Sprintf("V%03d", to),
				})
			}
		}
		for from := 0; from < size; from++ {
			for to := 0; to < size; to++ {
				if from == to || random.Intn(31) != 0 {
					continue
				}
				relations = append(relations, GenericTypeRelation{
					Sub: fmt.Sprintf("V%03d", from), Super: fmt.Sprintf("V%03d", to),
				})
			}
		}
		lowerSeed := random.Intn(8)
		upperSeed := 16 + random.Intn(8)
		lowerName := fmt.Sprintf("V%03d", lowerSeed)
		upperName := fmt.Sprintf("V%03d", upperSeed)
		lowerReachable, upperReachable := referenceGenericConstraintFixedPoint(size, relations, lowerName, upperName)
		expected := ""
		for index := 0; index < size; index++ {
			name := fmt.Sprintf("V%03d", index)
			if lowerReachable[name] && upperReachable[name] {
				expected = name
				break
			}
		}

		constraints := NewGenericConstraintSet()
		for _, relation := range relations {
			if err := constraints.AddSubtypeRelation(relation.Sub, relation.Super); err != nil {
				t.Fatal(err)
			}
		}
		if err := constraints.AddLowerBoundAt(lowerName, primitive("number"), "generated.lower"); err != nil {
			t.Fatal(err)
		}
		if err := constraints.AddUpperBoundAt(upperName, primitive("text"), "generated.upper"); err != nil {
			t.Fatal(err)
		}
		_, err := constraints.Solve()
		var constraintErr *GenericConstraintError
		if expected == "" {
			if err != nil {
				t.Fatalf("seed %d: Solve() error = %v, want no intersecting evidence", seed, err)
			}
			continue
		}
		if !errors.As(err, &constraintErr) {
			t.Fatalf("seed %d: Solve() error = %v, want conflict at %s", seed, err, expected)
		}
		if constraintErr.Variable != expected {
			t.Fatalf("seed %d: conflict variable = %s, want reference fixed-point result %s", seed, constraintErr.Variable, expected)
		}
		if constraintErr.FirstPath != "generated.lower" || constraintErr.SecondPath != "generated.upper" {
			t.Fatalf("seed %d: provenance = (%q, %q), want generated lower/upper sources", seed, constraintErr.FirstPath, constraintErr.SecondPath)
		}
	}
}

// referenceGenericConstraintShortestRoute reports the shortest lower-bound
// propagation route: bounds flow along Sub -> Super edges starting at the
// subject, so the route is rendered in travel order from start to target.
func referenceGenericConstraintShortestRoute(size int, relations []GenericTypeRelation, start, target string) string {
	return referenceGenericConstraintRoute(size, relations, start, target, false)
}

// referenceGenericConstraintReverseRoute reports the shortest upper-bound
// propagation route. Upper bounds flow along Super -> Sub edges starting at
// the annotated variable, so a conflict is described as the travel order from
// the upper seed to the conflicting variable.
func referenceGenericConstraintReverseRoute(size int, relations []GenericTypeRelation, start, target string) string {
	return referenceGenericConstraintRoute(size, relations, start, target, true)
}

func referenceGenericConstraintRoute(size int, relations []GenericTypeRelation, start, target string, reverse bool) string {
	adjacency := make(map[string][]string, size)
	for _, relation := range relations {
		if reverse {
			adjacency[relation.Super] = append(adjacency[relation.Super], relation.Sub)
			continue
		}
		adjacency[relation.Sub] = append(adjacency[relation.Sub], relation.Super)
	}
	for name := range adjacency {
		sort.Strings(adjacency[name])
	}
	queue := []string{start}
	previous := map[string]string{start: ""}
	for cursor := 0; cursor < len(queue); cursor++ {
		current := queue[cursor]
		if current == target {
			route := []string{target}
			for name := target; previous[name] != ""; name = previous[name] {
				route = append(route, previous[name])
			}
			for left, right := 0, len(route)-1; left < right; left, right = left+1, right-1 {
				route[left], route[right] = route[right], route[left]
			}
			return strings.Join(route, " -> ")
		}
		for _, next := range adjacency[current] {
			if _, seen := previous[next]; seen {
				continue
			}
			previous[next] = current
			queue = append(queue, next)
		}
	}
	return ""
}

func TestGenericConstraintGeneratedGraphDiagnosticsMatchShortestPathReference(t *testing.T) {
	const size = 18
	for seed := int64(301); seed <= 340; seed++ {
		random := rand.New(rand.NewSource(seed))
		relations := make([]GenericTypeRelation, 0, size*2)
		for from := 0; from < size; from++ {
			to := (from + 1) % size
			relations = append(relations, GenericTypeRelation{
				Sub: fmt.Sprintf("V%03d", from), Super: fmt.Sprintf("V%03d", to),
			})
		}
		for from := 0; from < size; from++ {
			for to := 0; to < size; to++ {
				if from == to || random.Intn(23) != 0 {
					continue
				}
				relations = append(relations, GenericTypeRelation{
					Sub: fmt.Sprintf("V%03d", from), Super: fmt.Sprintf("V%03d", to),
				})
			}
		}
		lowerIndex := random.Intn(size)
		upperIndex := random.Intn(size)
		for lowerIndex == upperIndex {
			upperIndex = random.Intn(size)
		}
		lowerName := fmt.Sprintf("V%03d", lowerIndex)
		upperName := fmt.Sprintf("V%03d", upperIndex)
		lowerReachable, upperReachable := referenceGenericConstraintFixedPoint(size, relations, lowerName, upperName)
		conflict := ""
		for index := 0; index < size; index++ {
			name := fmt.Sprintf("V%03d", index)
			if lowerReachable[name] && upperReachable[name] {
				conflict = name
				break
			}
		}
		if conflict == "" {
			t.Fatalf("seed %d: ring graph unexpectedly has no shared propagation vertex", seed)
		}
		wantLowerRoute := referenceGenericConstraintShortestRoute(size, relations, lowerName, conflict)
		wantUpperRoute := referenceGenericConstraintReverseRoute(size, relations, upperName, conflict)

		for _, reverse := range []bool{false, true} {
			constraints := NewGenericConstraintSet()
			for index := range relations {
				relation := relations[index]
				if reverse {
					relation = relations[len(relations)-1-index]
				}
				if err := constraints.AddSubtypeRelation(relation.Sub, relation.Super); err != nil {
					t.Fatal(err)
				}
			}
			if err := constraints.AddLowerBoundAt(lowerName, primitive("number"), "generated.lower"); err != nil {
				t.Fatal(err)
			}
			if err := constraints.AddUpperBoundAt(upperName, primitive("text"), "generated.upper"); err != nil {
				t.Fatal(err)
			}
			_, err := constraints.Solve()
			var constraintErr *GenericConstraintError
			if !errors.As(err, &constraintErr) {
				t.Fatalf("seed %d reverse=%t: Solve() error = %v, want conflict", seed, reverse, err)
			}
			if constraintErr.Variable != conflict {
				t.Fatalf("seed %d reverse=%t: conflict = %s, want %s", seed, reverse, constraintErr.Variable, conflict)
			}
			if constraintErr.FirstPropagation != wantLowerRoute || constraintErr.SecondPropagation != wantUpperRoute {
				t.Fatalf("seed %d reverse=%t: routes = (%q, %q), want (%q, %q)", seed, reverse,
					constraintErr.FirstPropagation, constraintErr.SecondPropagation, wantLowerRoute, wantUpperRoute)
			}
			if constraintErr.FirstPath != "generated.lower" || constraintErr.SecondPath != "generated.upper" {
				t.Fatalf("seed %d reverse=%t: provenance = (%q, %q)", seed, reverse, constraintErr.FirstPath, constraintErr.SecondPath)
			}
		}
	}
}

func TestGenericBoundIndexMatchesStructuralLookupAndTracksAddedBounds(t *testing.T) {
	initial := []Type{
		primitive("number"),
		Type{Kind: TypeList, Item: typePointer(primitive("number"))},
		NullableType(primitive("text")),
	}
	index := newGenericBoundIndex(initial)
	for _, bound := range initial {
		if got, want := index.key(bound), bound.String(); got != want {
			t.Fatalf("index key for %s = %q, want %q", bound.String(), got, want)
		}
	}

	unseen := primitive("logical")
	if got, want := index.key(unseen), unseen.String(); got != want {
		t.Fatalf("unindexed key = %q, want candidate spelling %q", got, want)
	}
	index.add(unseen)
	if got, want := index.key(unseen), unseen.String(); got != want {
		t.Fatalf("indexed key after add = %q, want %q", got, want)
	}

	// A structurally equivalent clone must resolve to the canonical spelling
	// selected when the index was built.
	clone := cloneType(initial[1])
	if got, want := index.key(clone), initial[1].String(); got != want {
		t.Fatalf("structural clone key = %q, want %q", got, want)
	}
}

func TestAppendUniqueGenericTypeIndexedMatchesLinearSemantics(t *testing.T) {
	tests := []struct {
		name string
		initial []Type
		candidate Type
		wantAdded bool
	}{
		{name:"append", initial:[]Type{primitive("number")}, candidate:primitive("text"), wantAdded:true},
		{name:"duplicate", initial:[]Type{primitive("number")}, candidate:primitive("number"), wantAdded:false},
		{name:"canonical replacement", initial:[]Type{{Kind:TypeFunction,Parameters:[]FunctionTypeParameter{{Name:"z",Type:primitive("number")}}}}, candidate:Type{Kind:TypeFunction,Parameters:[]FunctionTypeParameter{{Name:"a",Type:primitive("number")}}}, wantAdded:true},
	}
	for _, test := range tests {
		t.Run(test.name,func(t *testing.T) {
			index := newGenericBoundIndex(test.initial)
			got, added := appendUniqueGenericTypeIndexed(test.initial,test.candidate,index)
			want, wantAdded := appendUniqueGenericType(test.initial,test.candidate)
			if added != test.wantAdded { t.Fatalf("indexed added = %v, want %v",added,test.wantAdded) }
			if added != wantAdded { t.Fatalf("added mismatch: indexed=%v linear=%v",added,wantAdded) }
			if !reflect.DeepEqual(got,want) { t.Fatalf("indexed result %#v differs from linear %#v",got,want) }
			for position,bound := range got {
				key := string(encodeTypeFingerprint(bound))
				if indexedPosition,ok := index.positions[key]; !ok || indexedPosition != position {
					t.Fatalf("index position for %s = %d, %v; want %d",bound.String(),indexedPosition,ok,position)
				}
			}
		})
	}
}

func referenceCombineGenericBoundSources(first, second string) string {
	paths := make(map[string]struct{})
	for _, source := range []string{first, second} {
		for _, path := range strings.Split(source, ";") {
			path = strings.TrimSpace(path)
			if path == "" || path == "unspecified" { continue }
			paths[path] = struct{}{}
		}
	}
	if len(paths) == 0 { return "unspecified" }
	ordered := make([]string, 0, len(paths))
	for path := range paths { ordered = append(ordered, path) }
	sort.Strings(ordered)
	return strings.Join(ordered, "; ")
}

func TestCombineGenericBoundSourcesFastPathsMatchReference(t *testing.T) {
	tests := []struct {
		name, first, second string
	}{
		{name:"same path", first:"argument.value", second:"argument.value"},
		{name:"one unspecified", first:"unspecified", second:"argument.value"},
		{name:"empty and unspecified", first:"", second:"unspecified"},
		{name:"two paths ascending", first:"argument.a", second:"argument.b"},
		{name:"two paths descending", first:"argument.z", second:"argument.a"},
		{name:"duplicate in compound path", first:"argument.a; argument.b", second:"argument.a"},
		{name:"whitespace normalization", first:" argument.a ", second:"argument.b"},
		{name:"unspecified in compound path", first:"unspecified; argument.a", second:""},
		{name:"empty components", first:"; argument.a;;", second:"argument.a"},
	}
	for _, test := range tests {
		t.Run(test.name,func(t *testing.T) {
			got := combineGenericBoundSources(test.first,test.second)
			want := referenceCombineGenericBoundSources(test.first,test.second)
			if got != want { t.Fatalf("combine(%q, %q) = %q, want %q",test.first,test.second,got,want) }
		})
	}
}



func TestGenericConstraintSCCScheduleMatchesReferenceAcrossComponentDAG(t *testing.T) {
	// Three cyclic components connected by a diamond-shaped condensation DAG.
	// The lower and upper seeds meet in the final component through multiple
	// routes; the diagnostic must still choose shortest, then lexical routes.
	relations := []GenericTypeRelation{
		{Sub:"A0", Super:"A1"}, {Sub:"A1", Super:"A2"}, {Sub:"A2", Super:"A0"},
		{Sub:"B0", Super:"B1"}, {Sub:"B1", Super:"B2"}, {Sub:"B2", Super:"B0"},
		{Sub:"C0", Super:"C1"}, {Sub:"C1", Super:"C2"}, {Sub:"C2", Super:"C0"},
		{Sub:"A0", Super:"B0"}, {Sub:"A2", Super:"B1"},
		{Sub:"A1", Super:"C0"}, {Sub:"B2", Super:"C1"},
	}
	lowerSeed, upperSeed := "A0", "C2"
	// Reference graph traversal is independent of SCC numbering and solver
	// scheduling. The first common vertex is the deterministic conflict site.
	lowerReachable := map[string]bool{lowerSeed:true}
	upperReachable := map[string]bool{upperSeed:true}
	changed := true
	for changed {
		changed = false
		for _, relation := range relations {
			if lowerReachable[relation.Sub] && !lowerReachable[relation.Super] {
				lowerReachable[relation.Super] = true
				changed = true
			}
			if upperReachable[relation.Super] && !upperReachable[relation.Sub] {
				upperReachable[relation.Sub] = true
				changed = true
			}
		}
	}
	names := []string{"A0","A1","A2","B0","B1","B2","C0","C1","C2"}
	expectedConflict := ""
	for _, name := range names {
		if lowerReachable[name] && upperReachable[name] {
			expectedConflict = name
			break
		}
	}
	if expectedConflict == "" { t.Fatal("reference graph has no shared evidence vertex") }
	wantLowerRoute := referenceGenericConstraintShortestRoute(9, relations, lowerSeed, expectedConflict)
	wantUpperRoute := referenceGenericConstraintReverseRoute(9, relations, upperSeed, expectedConflict)

	for _, reverse := range []bool{false,true} {
		constraints := NewGenericConstraintSet()
		for index := range relations {
			relation := relations[index]
			if reverse { relation = relations[len(relations)-1-index] }
			if err := constraints.AddSubtypeRelation(relation.Sub,relation.Super); err != nil { t.Fatal(err) }
		}
		if err := constraints.AddLowerBoundAt(lowerSeed,primitive("number"),"diamond.lower"); err != nil { t.Fatal(err) }
		if err := constraints.AddUpperBoundAt(upperSeed,primitive("text"),"diamond.upper"); err != nil { t.Fatal(err) }
		_, err := constraints.Solve()
		var constraintErr *GenericConstraintError
		if !errors.As(err,&constraintErr) { t.Fatalf("reverse=%t: Solve() error = %v, want conflict",reverse,err) }
		if constraintErr.Variable != expectedConflict {
			t.Fatalf("reverse=%t: conflict variable = %s, want %s",reverse,constraintErr.Variable,expectedConflict)
		}
		if constraintErr.FirstPropagation != wantLowerRoute || constraintErr.SecondPropagation != wantUpperRoute {
			t.Fatalf("reverse=%t: routes = (%q,%q), want (%q,%q)",reverse,
				constraintErr.FirstPropagation,constraintErr.SecondPropagation,wantLowerRoute,wantUpperRoute)
		}
		if constraintErr.FirstPath != "diamond.lower" || constraintErr.SecondPath != "diamond.upper" {
			t.Fatalf("reverse=%t: paths = (%q,%q)",reverse,constraintErr.FirstPath,constraintErr.SecondPath)
		}
	}
}


func TestGenericConstraintSCCLocalSolverMatchesGeneratedCondensationDAGReference(t *testing.T) {
	const componentCount = 9
	const componentWidth = 3
	const size = componentCount * componentWidth
	for seed := int64(401); seed <= 460; seed++ {
		random := rand.New(rand.NewSource(seed))
		relations := make([]GenericTypeRelation, 0, size*2)
		// Every component is a directed cycle. Cross-component edges only
		// point forward, so the intended SCC partition is preserved and the
		// condensation graph is a generated DAG rather than one large SCC.
		for component := 0; component < componentCount; component++ {
			start := component * componentWidth
			for offset := 0; offset < componentWidth; offset++ {
				from := start + offset
				to := start + (offset+1)%componentWidth
				relations = append(relations, GenericTypeRelation{
					Sub: fmt.Sprintf("V%03d", from), Super: fmt.Sprintf("V%03d", to),
				})
			}
		}
		for fromComponent := 0; fromComponent < componentCount; fromComponent++ {
			for toComponent := fromComponent + 1; toComponent < componentCount; toComponent++ {
				for fromOffset := 0; fromOffset < componentWidth; fromOffset++ {
					for toOffset := 0; toOffset < componentWidth; toOffset++ {
						if random.Intn(13) != 0 { continue }
						from := fromComponent*componentWidth + fromOffset
						to := toComponent*componentWidth + toOffset
						relations = append(relations, GenericTypeRelation{
							Sub: fmt.Sprintf("V%03d", from), Super: fmt.Sprintf("V%03d", to),
						})
					}
				}
			}
		}

		lowerIndex := random.Intn(size)
		upperIndex := random.Intn(size)
		lowerSeed := fmt.Sprintf("V%03d", lowerIndex)
		upperSeed := fmt.Sprintf("V%03d", upperIndex)
		lowerReachable, upperReachable := referenceGenericConstraintFixedPoint(size, relations, lowerSeed, upperSeed)
		expectedConflict := ""
		for index := 0; index < size; index++ {
			name := fmt.Sprintf("V%03d", index)
			if lowerReachable[name] && upperReachable[name] {
				expectedConflict = name
				break
			}
		}
		wantLowerRoute, wantUpperRoute := "", ""
		if expectedConflict != "" {
			wantLowerRoute = referenceGenericConstraintShortestRoute(size, relations, lowerSeed, expectedConflict)
			wantUpperRoute = referenceGenericConstraintReverseRoute(size, relations, upperSeed, expectedConflict)
		}

		for _, reverse := range []bool{false, true} {
			constraints := NewGenericConstraintSet()
			for index := range relations {
				relation := relations[index]
				if reverse { relation = relations[len(relations)-1-index] }
				if err := constraints.AddSubtypeRelation(relation.Sub, relation.Super); err != nil {
					t.Fatal(err)
				}
			}
			if err := constraints.AddLowerBoundAt(lowerSeed, primitive("number"), "generated.scc.lower"); err != nil {
				t.Fatal(err)
			}
			if err := constraints.AddUpperBoundAt(upperSeed, primitive("text"), "generated.scc.upper"); err != nil {
				t.Fatal(err)
			}
			_, err := constraints.Solve()
			var constraintErr *GenericConstraintError
			if expectedConflict == "" {
				if err != nil {
					t.Fatalf("seed %d reverse=%t: Solve() error = %v, want no conflict", seed, reverse, err)
				}
				continue
			}
			if !errors.As(err, &constraintErr) {
				t.Fatalf("seed %d reverse=%t: Solve() error = %v, want conflict at %s", seed, reverse, err, expectedConflict)
			}
			if constraintErr.Variable != expectedConflict {
				t.Fatalf("seed %d reverse=%t: conflict variable = %s, want %s", seed, reverse, constraintErr.Variable, expectedConflict)
			}
			if constraintErr.FirstPropagation != wantLowerRoute || constraintErr.SecondPropagation != wantUpperRoute {
				t.Fatalf("seed %d reverse=%t: routes = (%q, %q), want (%q, %q)",
					seed, reverse, constraintErr.FirstPropagation, constraintErr.SecondPropagation, wantLowerRoute, wantUpperRoute)
			}
			if constraintErr.FirstPath != "generated.scc.lower" || constraintErr.SecondPath != "generated.scc.upper" {
				t.Fatalf("seed %d reverse=%t: provenance = (%q, %q), want generated SCC sources",
					seed, reverse, constraintErr.FirstPath, constraintErr.SecondPath)
			}
		}
	}
}


// referenceGenericConstraintMultiSeedFixedPoint computes the union of all
// lower- and upper-evidence reachability using repeated full relation scans.
// It intentionally shares no worklist, SCC, or adjacency implementation.
func referenceGenericConstraintMultiSeedFixedPoint(relations []GenericTypeRelation, lowerSeeds, upperSeeds []string) (map[string]bool, map[string]bool) {
	lower := make(map[string]bool, len(lowerSeeds))
	upper := make(map[string]bool, len(upperSeeds))
	for _, seed := range lowerSeeds {
		lower[seed] = true
	}
	for _, seed := range upperSeeds {
		upper[seed] = true
	}
	changed := true
	for changed {
		changed = false
		for _, relation := range relations {
			if lower[relation.Sub] && !lower[relation.Super] {
				lower[relation.Super] = true
				changed = true
			}
			if upper[relation.Super] && !upper[relation.Sub] {
				upper[relation.Sub] = true
				changed = true
			}
		}
	}
	return lower, upper
}

func TestGenericConstraintSCCSolverMatchesMultiSeedReferenceAcrossGeneratedDAGs(t *testing.T) {
	const componentCount = 8
	const componentWidth = 3
	const size = componentCount * componentWidth
	for seed := int64(501); seed <= 560; seed++ {
		random := rand.New(rand.NewSource(seed))
		relations := make([]GenericTypeRelation, 0, size*2)
		// Each three-node component is strongly connected. Cross-component
		// edges only move forward, preserving a nontrivial condensation DAG.
		for component := 0; component < componentCount; component++ {
			start := component * componentWidth
			for offset := 0; offset < componentWidth; offset++ {
				from := start + offset
				to := start + (offset+1)%componentWidth
				relations = append(relations, GenericTypeRelation{
					Sub: fmt.Sprintf("V%03d", from), Super: fmt.Sprintf("V%03d", to),
				})
			}
		}
		for fromComponent := 0; fromComponent < componentCount; fromComponent++ {
			for toComponent := fromComponent + 1; toComponent < componentCount; toComponent++ {
				for fromOffset := 0; fromOffset < componentWidth; fromOffset++ {
					for toOffset := 0; toOffset < componentWidth; toOffset++ {
						if random.Intn(17) != 0 {
							continue
						}
						from := fromComponent*componentWidth + fromOffset
						to := toComponent*componentWidth + toOffset
						relations = append(relations, GenericTypeRelation{
							Sub: fmt.Sprintf("V%03d", from), Super: fmt.Sprintf("V%03d", to),
						})
					}
				}
			}
		}

		// Select distinct entry points, allowing multiple seeds to land in
		// one SCC or in separate SCCs.
		lowerSeeds := []string{
			fmt.Sprintf("V%03d", random.Intn(size)),
			fmt.Sprintf("V%03d", random.Intn(size)),
		}
		upperSeeds := []string{
			fmt.Sprintf("V%03d", random.Intn(size)),
			fmt.Sprintf("V%03d", random.Intn(size)),
		}
		lowerReachable, upperReachable := referenceGenericConstraintMultiSeedFixedPoint(relations, lowerSeeds, upperSeeds)
		expectedConflict := ""
		for index := 0; index < size; index++ {
			name := fmt.Sprintf("V%03d", index)
			if lowerReachable[name] && upperReachable[name] {
				expectedConflict = name
				break
			}
		}

		for _, reverse := range []bool{false, true} {
			constraints := NewGenericConstraintSet()
			for index := range relations {
				relation := relations[index]
				if reverse {
					relation = relations[len(relations)-1-index]
				}
				if err := constraints.AddSubtypeRelation(relation.Sub, relation.Super); err != nil {
					t.Fatal(err)
				}
			}
			for index, name := range lowerSeeds {
				if reverse {
					name = lowerSeeds[len(lowerSeeds)-1-index]
				}
				if err := constraints.AddLowerBoundAt(name, primitive("number"), fmt.Sprintf("multi.lower.%s", name)); err != nil {
					t.Fatal(err)
				}
			}
			for index, name := range upperSeeds {
				if reverse {
					name = upperSeeds[len(upperSeeds)-1-index]
				}
				if err := constraints.AddUpperBoundAt(name, primitive("text"), fmt.Sprintf("multi.upper.%s", name)); err != nil {
					t.Fatal(err)
				}
			}

			_, err := constraints.Solve()
			var constraintErr *GenericConstraintError
			if expectedConflict == "" {
				if err != nil {
					t.Fatalf("seed %d reverse=%t: Solve() error = %v, want no conflict", seed, reverse, err)
				}
				continue
			}
			if !errors.As(err, &constraintErr) {
				t.Fatalf("seed %d reverse=%t: Solve() error = %v, want conflict at %s", seed, reverse, err, expectedConflict)
			}
			if constraintErr.Variable != expectedConflict {
				t.Fatalf("seed %d reverse=%t: conflict variable = %s, want reference fixed-point result %s",
					seed, reverse, constraintErr.Variable, expectedConflict)
			}
			if constraintErr.FirstPath == "" || constraintErr.SecondPath == "" {
				t.Fatalf("seed %d reverse=%t: conflict lost source provenance: %#v", seed, reverse, constraintErr)
			}
		}
	}
}


func TestGenericConstraintSCCMultiSeedCompatibleSubstitutionsMatchReference(t *testing.T) {
	const componentCount = 7
	const componentWidth = 3
	const size = componentCount * componentWidth
	for seed := int64(601); seed <= 640; seed++ {
		random := rand.New(rand.NewSource(seed))
		relations := make([]GenericTypeRelation, 0, size*2)
		for component := 0; component < componentCount; component++ {
			start := component * componentWidth
			for offset := 0; offset < componentWidth; offset++ {
				from := start + offset
				to := start + (offset+1)%componentWidth
				relations = append(relations, GenericTypeRelation{
					Sub: fmt.Sprintf("V%03d", from), Super: fmt.Sprintf("V%03d", to),
				})
			}
		}
		for fromComponent := 0; fromComponent < componentCount; fromComponent++ {
			for toComponent := fromComponent + 1; toComponent < componentCount; toComponent++ {
				for fromOffset := 0; fromOffset < componentWidth; fromOffset++ {
					for toOffset := 0; toOffset < componentWidth; toOffset++ {
						if random.Intn(19) != 0 {
							continue
						}
						from := fromComponent*componentWidth + fromOffset
						to := toComponent*componentWidth + toOffset
						relations = append(relations, GenericTypeRelation{
							Sub: fmt.Sprintf("V%03d", from), Super: fmt.Sprintf("V%03d", to),
						})
					}
				}
			}
		}
		lowerSeeds := []string{
			fmt.Sprintf("V%03d", random.Intn(size)),
			fmt.Sprintf("V%03d", random.Intn(size)),
			fmt.Sprintf("V%03d", random.Intn(size)),
		}
		upperSeeds := []string{
			fmt.Sprintf("V%03d", random.Intn(size)),
			fmt.Sprintf("V%03d", random.Intn(size)),
		}
		lowerReachable, _ := referenceGenericConstraintMultiSeedFixedPoint(relations, lowerSeeds, upperSeeds)
		want := make(map[string]Type)
		for index := 0; index < size; index++ {
			name := fmt.Sprintf("V%03d", index)
			if lowerReachable[name] {
				want[name] = primitive("number")
			}
		}

		for _, reverse := range []bool{false, true} {
			constraints := NewGenericConstraintSet()
			for index := range relations {
				relation := relations[index]
				if reverse {
					relation = relations[len(relations)-1-index]
				}
				if err := constraints.AddSubtypeRelation(relation.Sub, relation.Super); err != nil {
					t.Fatal(err)
				}
			}
			for index, name := range lowerSeeds {
				if reverse {
					name = lowerSeeds[len(lowerSeeds)-1-index]
				}
				if err := constraints.AddLowerBoundAt(name, primitive("number"), "compatible.lower."+name); err != nil {
					t.Fatal(err)
				}
			}
			for index, name := range upperSeeds {
				if reverse {
					name = upperSeeds[len(upperSeeds)-1-index]
				}
				if err := constraints.AddUpperBoundAt(name, AnyType(), "compatible.upper."+name); err != nil {
					t.Fatal(err)
				}
			}
			got, err := constraints.Solve()
			if err != nil {
				t.Fatalf("seed %d reverse=%t: Solve() error = %v, want compatible substitutions", seed, reverse, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d reverse=%t: substitutions differ from multi-seed reference\ngot:  %#v\nwant: %#v",
					seed, reverse, got, want)
			}
		}
	}
}
