package semantic

import "testing"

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
