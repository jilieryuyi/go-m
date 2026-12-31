package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestMemberTypeCacheEvictsRemovedDeclaration(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; Removed = 1; Kept = 2;")
	newProgram := parseDependencyProgram(t, "section Main; Kept = 2;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	cache := NewMemberTypeCache()

	var removedOld, keptOld *ast.SectionMember
	for member := range oldGraph.Nodes {
		if member.Name == nil {
			continue
		}
		switch member.Name.Name {
		case "Removed":
			removedOld = member
		case "Kept":
			keptOld = member
		}
	}
	if removedOld == nil || keptOld == nil {
		t.Fatal("old graph is missing expected members")
	}
	if !cache.Store(oldGraph, removedOld, primitive("number")) ||
		!cache.Store(oldGraph, keptOld, primitive("text")) {
		t.Fatal("failed to populate old snapshot cache")
	}

	plan := CompareDependencyGraphs(oldGraph, newGraph).PlanIncrementalAnalysisByKind(oldGraph, newGraph, MemberDependencyType)
	if len(plan.Diff.Removed) != 1 {
		t.Fatalf("removed changes = %d, want 1", len(plan.Diff.Removed))
	}
	if got := cache.ApplyPlan(plan); got != 1 {
		t.Fatalf("invalidated %d entries, want only removed declaration", got)
	}
	var keptNew *ast.SectionMember
	for member := range newGraph.Nodes {
		if member.Name != nil && member.Name.Name == "Kept" {
			keptNew = member
		}
	}
	if keptNew == nil {
		t.Fatal("new graph is missing Kept")
	}
	if typ, ok := cache.Get(newGraph, keptNew); !ok || typ.Name != "text" {
		t.Fatalf("unaffected entry was not migrated: %#v, %v", typ, ok)
	}
	if stats := cache.Stats(); stats.Entries != 1 || stats.Invalidated != 1 {
		t.Fatalf("unexpected cache stats: %#v", stats)
	}
}
