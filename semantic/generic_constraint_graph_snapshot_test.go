package semantic

import (
	"fmt"
	"testing"
)

func TestGenericConstraintGraphSnapshotIsDeterministicAndTopological(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range []GenericTypeRelation{
		{Sub:"B",Super:"C"},
		{Sub:"A",Super:"B"},
		{Sub:"C",Super:"D"},
		{Sub:"D",Super:"C"},
	} {
		if err:=constraints.AddSubtypeRelation(relation.Sub,relation.Super); err!=nil { t.Fatal(err) }
	}
	if err:=constraints.AddLowerBoundAt("A",primitive("number"),"argument"); err!=nil { t.Fatal(err) }
	snapshot:=constraints.GraphSnapshot()
	if len(snapshot.Nodes)!=4 || len(snapshot.Edges)!=4 { t.Fatalf("snapshot nodes/edges = %d/%d, want 4/4",len(snapshot.Nodes),len(snapshot.Edges)) }
	if len(snapshot.Components)!=3 || len(snapshot.CyclicComponents)!=1 || len(snapshot.TopologicalOrder)!=3 {
		t.Fatalf("unexpected topology: components=%v cycles=%v order=%v",snapshot.Components,snapshot.CyclicComponents,snapshot.TopologicalOrder)
	}
	position:=make(map[int]int)
	for order,index:=range snapshot.TopologicalOrder { position[index]=order }
	componentOf:=make(map[string]int)
	for index,component:=range snapshot.Components { for _,name:=range component { componentOf[name]=index } }
	for _,edge:=range snapshot.Edges {
		from,to:=componentOf[edge.Sub],componentOf[edge.Super]
		if from!=to && position[from]>=position[to] { t.Fatalf("topological order violates %s <: %s: %v",edge.Sub,edge.Super,snapshot.TopologicalOrder) }
	}
	for i:=1;i<len(snapshot.Nodes);i++ {
		if snapshot.Nodes[i-1].Name>=snapshot.Nodes[i].Name { t.Fatalf("nodes not sorted: %v",snapshot.Nodes) }
	}
}

func TestGenericConstraintGraphSnapshotIsDetached(t *testing.T) {
	constraints:=NewGenericConstraintSet()
	if err:=constraints.AddLowerBound("A",primitive("number")); err!=nil { t.Fatal(err) }
	if err:=constraints.AddSubtypeRelation("A","B"); err!=nil { t.Fatal(err) }
	snapshot:=constraints.GraphSnapshot()
	snapshot.Nodes[0].Name="mutated"
	snapshot.Nodes[0].LowerBounds[0]=primitive("text")
	snapshot.Edges[0].Sub="mutated"
	snapshot.Components[0][0]="mutated"
	snapshot.TopologicalOrder[0]=999

	again:=constraints.GraphSnapshot()
	if again.Nodes[0].Name!="A" || again.Nodes[0].LowerBounds[0].Name!="number" ||
		again.Edges[0].Sub!="A" || again.TopologicalOrder[0]==999 {
		t.Fatalf("snapshot mutation leaked into constraint set: %#v",again)
	}
}

func TestGenericConstraintGraphSnapshotIncludesIsolatedVariables(t *testing.T) {
	constraints:=NewGenericConstraintSet()
	if err:=constraints.AddUpperBound("Solo",primitive("number")); err!=nil { t.Fatal(err) }
	snapshot:=constraints.GraphSnapshot()
	if len(snapshot.Nodes)!=1 || snapshot.Nodes[0].Name!="Solo" || len(snapshot.Components)!=1 {
		t.Fatalf("snapshot omitted isolated variable: %#v",snapshot)
	}
	if len(snapshot.TopologicalOrder)!=1 || snapshot.TopologicalOrder[0]!=0 {
		t.Fatalf("isolated component order = %v, want [0]",snapshot.TopologicalOrder)
	}
}


func TestGenericConstraintGraphSnapshotPreservesSortedEvidenceProvenance(t *testing.T) {
	build := func(reverse bool) *GenericConstraintSet {
		constraints := NewGenericConstraintSet()
		if reverse {
			if err := constraints.AddLowerBoundAt("T", primitive("text"), "source.text"); err != nil { t.Fatal(err) }
			if err := constraints.AddLowerBoundAt("T", primitive("number"), "source.number"); err != nil { t.Fatal(err) }
		} else {
			if err := constraints.AddLowerBoundAt("T", primitive("number"), "source.number"); err != nil { t.Fatal(err) }
			if err := constraints.AddLowerBoundAt("T", primitive("text"), "source.text"); err != nil { t.Fatal(err) }
		}
		if err := constraints.AddUpperBoundAt("T", primitive("any"), "declared.upper"); err != nil { t.Fatal(err) }
		return constraints
	}
	first, second := build(false).GraphSnapshot(), build(true).GraphSnapshot()
	if len(first.Nodes) != 1 || len(second.Nodes) != 1 { t.Fatalf("unexpected node count: %d / %d",len(first.Nodes),len(second.Nodes)) }
	a,b := first.Nodes[0],second.Nodes[0]
	if len(a.LowerBounds)!=2 || len(a.LowerBoundSources)!=2 { t.Fatalf("lower evidence/provenance = %#v / %#v",a.LowerBounds,a.LowerBoundSources) }
	for index:=range a.LowerBounds {
		if a.LowerBounds[index].String()!=b.LowerBounds[index].String() || a.LowerBoundSources[index]!=b.LowerBoundSources[index] {
			t.Fatalf("snapshot evidence depends on insertion order: %#v vs %#v",a,b)
		}
	}
	if a.LowerBoundSources[0]!="source.number" || a.LowerBoundSources[1]!="source.text" {
		t.Fatalf("lower sources = %v, want [source.number source.text]",a.LowerBoundSources)
	}
	if len(a.UpperBoundSources)!=1 || a.UpperBoundSources[0]!="declared.upper" {
		t.Fatalf("upper sources = %v",a.UpperBoundSources)
	}
	a.LowerBoundSources[0]="mutated"
	if first.Nodes[0].LowerBoundSources[0]!="mutated" || second.Nodes[0].LowerBoundSources[0]=="mutated" {
		t.Fatal("snapshot provenance unexpectedly aliases another snapshot")
	}
}

func TestGenericConstraintGraphSnapshotLargeChain(t *testing.T) {
	const count=1200
	constraints:=NewGenericConstraintSet()
	for index:=0;index<count-1;index++ {
		if err:=constraints.AddSubtypeRelation(fmt.Sprintf("T%04d",index),fmt.Sprintf("T%04d",index+1)); err!=nil { t.Fatal(err) }
	}
	snapshot:=constraints.GraphSnapshot()
	if len(snapshot.Nodes)!=count || len(snapshot.Edges)!=count-1 ||
		len(snapshot.Components)!=count || len(snapshot.TopologicalOrder)!=count {
		t.Fatalf("large graph dimensions = nodes:%d edges:%d components:%d order:%d",
			len(snapshot.Nodes),len(snapshot.Edges),len(snapshot.Components),len(snapshot.TopologicalOrder))
	}
	for index,component:=range snapshot.TopologicalOrder {
		if component!=index { t.Fatalf("chain topological order[%d] = %d, want %d",index,component,index) }
	}
}


func TestGenericConstraintGraphSnapshotPreservesAllRelationDeclarationLocations(t *testing.T) {
	first := SourceSpan{File: "one.m", Start: 1, End: 2}
	second := SourceSpan{File: "two.m", Start: 3, End: 4}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelationAt("T", "U", &first); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelationAt("T", "U", &second); err != nil { t.Fatal(err) }
	snapshot := constraints.GraphSnapshot()
	if len(snapshot.Edges) != 1 || len(snapshot.Edges[0].Locations) != 2 {
		t.Fatalf("snapshot edge locations = %+v", snapshot.Edges)
	}
	if snapshot.Edges[0].Locations[0] != first || snapshot.Edges[0].Locations[1] != second {
		t.Fatalf("snapshot locations = %+v, want both sorted spans", snapshot.Edges[0].Locations)
	}
	snapshot.Edges[0].Locations[0].File = "mutated.m"
	again := constraints.GraphSnapshot()
	if again.Edges[0].Locations[0].File != "one.m" {
		t.Fatal("mutating snapshot relation locations changed constraint set")
	}
}
