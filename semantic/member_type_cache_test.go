package semantic

import ("testing"; "github.com/jilieryuyi/go-m/ast")

func TestMemberTypeCacheSnapshotAndSelectiveInvalidation(t *testing.T) {
	oldProgram := parseDependencyProgram(t, `section Main;
		Root = 1;
		TypeConsumer = type nullable (Root);
		Independent = 2;`)
	newProgram := parseDependencyProgram(t, `section Main;
		Root = 3;
		TypeConsumer = type nullable (Root);
		Independent = 2;`)
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	cache := NewMemberTypeCache()

	find := func(graph *DependencyGraph, name string) *ast.SectionMember {
		t.Helper()
		for member := range graph.Nodes {
			if member.Name != nil && member.Name.Name == name {
				return member
			}
		}
		t.Fatalf("member %q not found", name)
		return nil
	}
	rootOld, consumerOld, independentOld := find(oldGraph, "Root"), find(oldGraph, "TypeConsumer"), find(oldGraph, "Independent")
	if !cache.Store(oldGraph, rootOld, primitive("number")) ||
		!cache.Store(oldGraph, consumerOld, NullableType(primitive("text"))) ||
		!cache.Store(oldGraph, independentOld, primitive("logical")) {
		t.Fatal("failed to store uniquely identified member types")
	}
	if got, ok := cache.Get(oldGraph, rootOld); !ok || got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("old snapshot lookup = %#v, %v", got, ok)
	}

	diff := CompareDependencyGraphs(oldGraph, newGraph)
	plan := diff.PlanIncrementalAnalysisByKind(oldGraph, newGraph, MemberDependencyType)
	removed := cache.ApplyPlan(plan)
	if removed != 2 {
		t.Fatalf("invalidated %d entries, want Root and TypeConsumer (2)", removed)
	}
	rootNew, consumerNew, independentNew := find(newGraph, "Root"), find(newGraph, "TypeConsumer"), find(newGraph, "Independent")
	if _, ok := cache.Get(newGraph, rootNew); ok {
		t.Fatal("changed root type survived snapshot advance")
	}
	if _, ok := cache.Get(newGraph, consumerNew); ok {
		t.Fatal("type-dependent consumer survived snapshot advance")
	}
	if got, ok := cache.Get(newGraph, independentNew); !ok || got.Kind != TypePrimitive || got.Name != "logical" {
		t.Fatalf("unaffected entry was not carried forward: %#v, %v", got, ok)
	}
	if _, ok := cache.Get(oldGraph, independentOld); ok {
		t.Fatal("old snapshot entry remained addressable after advance")
	}
	stats := cache.Stats()
	if stats.Invalidated != 2 || stats.Entries != 1 {
		t.Fatalf("cache stats = %#v", stats)
	}
}

func TestMemberTypeCacheRejectsAmbiguousAndUnknownMembers(t *testing.T) {
	program := parseDependencyProgram(t, `section Main;
		A = 1;
		A = 2;`)
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCache()
	for member := range graph.Nodes {
		if cache.Store(graph, member, primitive("number")) {
			t.Fatal("cache accepted an ambiguous member identity")
		}
	}
	if cache.Stats().Entries != 0 {
		t.Fatalf("ambiguous entries were stored: %#v", cache.Stats())
	}
}

func TestMemberTypeCacheCloneAndSnapshotInvalidation(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	var member *ast.SectionMember
	for candidate := range graph.Nodes {
		member = candidate
	}
	cache := NewMemberTypeCache()
	original := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("number")}}}
	if !cache.Store(graph, member, original) {
		t.Fatal("store failed")
	}
	original.Fields[0].Type.Name = "mutated"
	got, ok := cache.Get(graph, member)
	if !ok || got.Fields[0].Type.Name != "number" {
		t.Fatalf("cache retained caller-owned type graph: %#v, %v", got, ok)
	}
	if removed := cache.InvalidateSnapshot(graph.SnapshotVersion()); removed != 1 {
		t.Fatalf("snapshot invalidation removed %d entries, want 1", removed)
	}
	if _, ok := cache.Get(graph, member); ok {
		t.Fatal("invalidated entry remained available")
	}
}
