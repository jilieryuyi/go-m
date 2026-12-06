package semantic

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func benchmarkMemberTypeCacheTarget(b *testing.B) (*DependencyGraph, *ast.SectionMember) {
	b.Helper()
	program, diagnostics := parser.Parse(`section Main;
		Root = 1;
		Consumer = Root + 1;
		Independent = 9;`)
	if len(diagnostics) != 0 {
		b.Fatalf("parse benchmark program: %v", diagnostics)
	}
	graph := BuildDependencyGraph(program, Resolve(program))
	for member := range graph.Nodes {
		if member.Name != nil && member.Name.Name == "Independent" {
			return graph, member
		}
	}
	b.Fatal("benchmark member Independent not found")
	return nil, nil
}

func BenchmarkMemberTypeCacheGet(b *testing.B) {
	graph, member := benchmarkMemberTypeCacheTarget(b)
	cache := NewMemberTypeCache()
	if !cache.Store(graph, member, primitive("number")) {
		b.Fatal("failed to seed cache")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok := cache.Get(graph, member); !ok {
			b.Fatal("expected cache hit")
		}
	}
}

func BenchmarkMemberTypeCacheGetParallel(b *testing.B) {
	graph, member := benchmarkMemberTypeCacheTarget(b)
	cache := NewMemberTypeCache()
	if !cache.Store(graph, member, primitive("number")) {
		b.Fatal("failed to seed cache")
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, ok := cache.Get(graph, member); !ok {
				b.Error("expected cache hit")
			}
		}
	})
}

func BenchmarkMemberTypeCacheStore(b *testing.B) {
	graph, member := benchmarkMemberTypeCacheTarget(b)
	cache := NewMemberTypeCache()
	value := primitive("number")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !cache.Store(graph, member, value) {
			b.Fatal("store failed")
		}
	}
}

func BenchmarkMemberTypeCacheRetainSnapshots(b *testing.B) {
	var source strings.Builder
	source.WriteString("section Main;\n")
	for i := 0; i < 256; i++ {
		fmt.Fprintf(&source, "Member%d = %d;\n", i, i)
	}
	program, diagnostics := parser.Parse(source.String())
	if len(diagnostics) != 0 {
		b.Fatalf("parse benchmark program: %v", diagnostics)
	}
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCache()
	for member := range graph.Nodes {
		if !cache.Store(graph, member, primitive("number")) {
			b.Fatal("failed to seed cache")
		}
	}
	version := graph.SnapshotVersion()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cache.RetainSnapshots(version)
	}
}

func BenchmarkMemberTypeCacheInvalidateSnapshotAcrossPartitions(b *testing.B) {
	cache := NewMemberTypeCache()
	var targetGraph *DependencyGraph
	var targetMember *ast.SectionMember
	for i := 0; i < 128; i++ {
		program, diagnostics := parser.Parse("section Main; A = 1;")
		if len(diagnostics) != 0 {
			b.Fatalf("parse snapshot %d: %v", i, diagnostics)
		}
		graph := BuildDependencyGraph(program, Resolve(program))
		var member *ast.SectionMember
		for candidate := range graph.Nodes {
			if candidate.Name != nil && candidate.Name.Name == "A" {
				member = candidate
				break
			}
		}
		if member == nil || !cache.Store(graph, member, primitive("number")) {
			b.Fatalf("failed to seed snapshot %d", i)
		}
		if i == 64 {
			targetGraph, targetMember = graph, member
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !cache.Store(targetGraph, targetMember, primitive("number")) {
			b.Fatal("failed to refresh target partition")
		}
		if removed := cache.InvalidateSnapshot(targetGraph.SnapshotVersion()); removed != 1 {
			b.Fatalf("removed %d entries, want 1", removed)
		}
	}
}

func BenchmarkMemberTypeCacheLRUSnapshotEviction(b *testing.B) {
	const capacity = 64
	const snapshots = capacity * 2
	graphs := make([]*DependencyGraph, snapshots)
	members := make([]*ast.SectionMember, snapshots)
	for i := 0; i < snapshots; i++ {
		program, diagnostics := parser.Parse("section Main; A = 1;")
		if len(diagnostics) != 0 {
			b.Fatalf("parse snapshot %d: %v", i, diagnostics)
		}
		graphs[i] = BuildDependencyGraph(program, Resolve(program))
		for member := range graphs[i].Nodes {
			if member.Name != nil && member.Name.Name == "A" {
				members[i] = member
				break
			}
		}
		if members[i] == nil {
			b.Fatalf("snapshot %d has no A member", i)
		}
	}
	cache := NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{MaxSnapshots: capacity})
	for i := 0; i < capacity; i++ {
		if !cache.Store(graphs[i], members[i], primitive("number")) {
			b.Fatalf("failed to seed snapshot %d", i)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		index := i % capacity
		if (i/capacity)%2 == 0 {
			index += capacity
		}
		if !cache.Store(graphs[index], members[index], primitive("number")) {
			b.Fatalf("failed to store snapshot %d", index)
		}
	}
}
