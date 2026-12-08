package runtime

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
)

func FuzzCloneTablePlanNodePreservesTreeAndOwnership(f *testing.F) {
	f.Add([]byte{0x03, 0x01, 0x82, 0x44, 0x17, 0x91, 0x02, 0x7f})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		// Bound the generated graph so fuzzing focuses on shape and ownership
		// invariants rather than unbounded test-fixture construction.
		if len(data) > 512 {
			data = data[:512]
		}
		cursor := 0
		source := buildFuzzTablePlanNode(data, &cursor, 0)
		clone := cloneTablePlanNode(source)

		if !reflect.DeepEqual(clone, source) {
			t.Fatalf("clone differs from source:\nclone:  %#v\nsource: %#v", clone, source)
		}
		assertFuzzPlanRangesClipped(t, clone)

		// JSON is the public interchange boundary for plan snapshots. A
		// round-trip must preserve every exported node and lineage field.
		encoded, err := json.Marshal(clone)
		if err != nil {
			t.Fatalf("marshal cloned plan: %v", err)
		}
		var decoded TablePlanNode
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("unmarshal cloned plan: %v", err)
		}
		if !reflect.DeepEqual(decoded, clone) {
			t.Fatalf("JSON round-trip changed plan metadata:\ndecoded: %#v\nclone: %#v", decoded, clone)
		}

		// Node IDs must be independent of the prior IDs and stable for the
		// same tree shape. Assign on detached copies to avoid changing source.
		firstIDs := cloneTablePlanNode(clone)
		secondIDs := cloneTablePlanNode(clone)
		assignTablePlanNodeIDs(&firstIDs, "n0")
		assignTablePlanNodeIDs(&secondIDs, "n0")
		if !reflect.DeepEqual(firstIDs, secondIDs) {
			t.Fatal("identical plan shapes received different node IDs")
		}
		assertFuzzPlanIDs(t, firstIDs)

		// Keep an independent expected copy, then mutate every reachable
		// clone-owned slice. The source and its expected snapshot must remain
		// unchanged, including nested lineage paths and references.
		expected := cloneTablePlanNode(source)
		mutateFuzzTablePlanNode(&clone)
		if !reflect.DeepEqual(source, expected) {
			t.Fatal("mutating cloned plan changed source storage")
		}

		// Mutate the source in turn and verify the already-mutated clone is
		// still unchanged by writes through the source's backing arrays.
		cloneAfterMutation := cloneTablePlanNode(clone)
		mutateFuzzTablePlanNode(&source)
		if !reflect.DeepEqual(clone, cloneAfterMutation) {
			t.Fatal("mutating source plan changed cloned storage")
		}
	})
}

func buildFuzzTablePlanNode(data []byte, cursor *int, depth int) TablePlanNode {
	next := byte(0)
	if *cursor < len(data) {
		next = data[*cursor]
		(*cursor)++
	}
	node := TablePlanNode{
		ID:        "id-" + strconv.Itoa(depth),
		Operation: "op-" + strconv.Itoa(int(next)),
		Details:   "details-" + strconv.Itoa(*cursor),
	}
	columnCount := int(next >> 4 & 3)
	if columnCount > 0 {
		node.OutputColumns = make([]string, columnCount)
		for i := range node.OutputColumns {
			node.OutputColumns[i] = "column-" + strconv.Itoa(i) + "-" + strconv.Itoa(int(next))
		}
	}
	lineageCount := int(next >> 6 & 1)
	if lineageCount > 0 {
		node.ColumnLineage = []ColumnLineage{{
			OutputName: "output",
			SourceName: "source",
			SourcePath: []string{"nested", strconv.Itoa(depth)},
			SourceColumns: []string{"input-a", "input-b"},
			Sources: []ColumnLineageSource{{
				InputIndex: depth,
				ColumnName: "input",
				Path: []string{"source", "field"},
			}},
			References: []ColumnDependencyReference{{Column: "reference"}},
		}}
	}
	if depth >= 8 {
		return node
	}
	childCount := int(next & 3)
	if childCount == 0 {
		return node
	}
	node.Children = make([]TablePlanNode, childCount)
	for i := range node.Children {
		node.Children[i] = buildFuzzTablePlanNode(data, cursor, depth+1)
	}
	return node
}

func assertFuzzPlanRangesClipped(t *testing.T, root TablePlanNode) {
	t.Helper()
	stack := []TablePlanNode{root}
	for len(stack) > 0 {
		last := len(stack) - 1
		node := stack[last]
		stack = stack[:last]
		if node.Children != nil && cap(node.Children) != len(node.Children) {
			t.Fatalf("%s child capacity = %d, len = %d", node.Operation, cap(node.Children), len(node.Children))
		}
		if node.OutputColumns != nil && cap(node.OutputColumns) != len(node.OutputColumns) {
			t.Fatalf("%s output capacity = %d, len = %d", node.Operation, cap(node.OutputColumns), len(node.OutputColumns))
		}
		if node.ColumnLineage != nil && cap(node.ColumnLineage) != len(node.ColumnLineage) {
			t.Fatalf("%s lineage capacity = %d, len = %d", node.Operation, cap(node.ColumnLineage), len(node.ColumnLineage))
		}
		for _, lineage := range node.ColumnLineage {
			if lineage.SourcePath != nil && cap(lineage.SourcePath) != len(lineage.SourcePath) {
				t.Fatal("source path capacity is not clipped")
			}
			if lineage.SourceColumns != nil && cap(lineage.SourceColumns) != len(lineage.SourceColumns) {
				t.Fatal("source columns capacity is not clipped")
			}
			if lineage.Sources != nil && cap(lineage.Sources) != len(lineage.Sources) {
				t.Fatal("lineage sources capacity is not clipped")
			}
			for _, source := range lineage.Sources {
				if source.Path != nil && cap(source.Path) != len(source.Path) {
					t.Fatal("lineage source path capacity is not clipped")
				}
			}
			if lineage.References != nil && cap(lineage.References) != len(lineage.References) {
				t.Fatal("lineage references capacity is not clipped")
			}
		}
		for i := range node.Children {
			stack = append(stack, node.Children[i])
		}
	}
}

func mutateFuzzTablePlanNode(root *TablePlanNode) {
	if root == nil {
		return
	}
	root.ID = "mutated"
	root.Operation = "mutated"
	if len(root.OutputColumns) > 0 {
		root.OutputColumns[0] = "mutated"
	}
	if len(root.ColumnLineage) > 0 {
		lineage := &root.ColumnLineage[0]
		lineage.OutputName = "mutated"
		if len(lineage.SourcePath) > 0 {
			lineage.SourcePath[0] = "mutated"
		}
		if len(lineage.SourceColumns) > 0 {
			lineage.SourceColumns[0] = "mutated"
		}
		if len(lineage.Sources) > 0 {
			lineage.Sources[0].ColumnName = "mutated"
			if len(lineage.Sources[0].Path) > 0 {
				lineage.Sources[0].Path[0] = "mutated"
			}
		}
		if len(lineage.References) > 0 {
			lineage.References[0].Column = "mutated"
		}
	}
	for i := range root.Children {
		mutateFuzzTablePlanNode(&root.Children[i])
	}
}

func assertFuzzPlanIDs(t *testing.T, root TablePlanNode) {
	t.Helper()
	type pending struct {
		node *TablePlanNode
		id   string
	}
	stack := []pending{{node: &root, id: "n0"}}
	for len(stack) > 0 {
		last := len(stack) - 1
		current := stack[last]
		stack = stack[:last]
		if current.node.ID != current.id {
			t.Fatalf("node ID = %q, want %q", current.node.ID, current.id)
		}
		for i := len(current.node.Children) - 1; i >= 0; i-- {
			stack = append(stack, pending{
				node: &current.node.Children[i],
				id:   tablePlanChildNodeID(current.id, i),
			})
		}
	}
}
