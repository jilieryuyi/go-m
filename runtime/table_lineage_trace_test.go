package runtime

import (
	"reflect"
	"strings"
	"testing"
)

func TestTraceColumnLineageFollowsExplicitProjectionAndRenameMappings(t *testing.T) {
	source := &Table{columns: []TableColumn{{Name: "payload"}}}
	renamed := &Table{
		columns:         []TableColumn{{Name: "payload"}},
		planOperation:   "Rename",
		planSources:     []*Table{source},
		columnLineage:   []ColumnLineage{{OutputName: "payload", SourceName: "payload", SourceOperation: "LazySource"}},
	}
	projected := &Table{
		columns:       []TableColumn{{Name: "body"}},
		planOperation: "Project",
		planSources:   []*Table{renamed},
		columnLineage: []ColumnLineage{{OutputName: "body", SourceName: "payload", SourceOperation: "Rename"}},
	}

	trace, err := projected.TraceColumnLineage("body")
	if err != nil {
		t.Fatal(err)
	}
	if len(trace) != 2 {
		t.Fatalf("trace length = %d, want 2: %#v", len(trace), trace)
	}
	if !reflect.DeepEqual(trace[0], ColumnLineage{OutputName: "body", SourceName: "payload", SourceOperation: "Rename"}) {
		t.Fatalf("first mapping = %#v", trace[0])
	}
	if !reflect.DeepEqual(trace[1], ColumnLineage{OutputName: "payload", SourceName: "payload", SourceOperation: "LazySource"}) {
		t.Fatalf("second mapping = %#v", trace[1])
	}
}

func TestTraceColumnLineageStopsAtUnmappedOperator(t *testing.T) {
	source := &Table{columns: []TableColumn{{Name: "id"}}}
	filtered := &Table{
		columns:       []TableColumn{{Name: "id"}},
		planOperation: "Filter",
		planSources:   []*Table{source},
	}
	trace, err := filtered.TraceColumnLineage("id")
	if err != nil {
		t.Fatal(err)
	}
	if len(trace) != 0 {
		t.Fatalf("unmapped identity path must not invent lineage: %#v", trace)
	}
}

func TestTraceColumnLineageRejectsAmbiguousJoinSource(t *testing.T) {
	left := &Table{columns: []TableColumn{{Name: "id"}}}
	right := &Table{columns: []TableColumn{{Name: "id"}}}
	joined := &Table{
		columns:       []TableColumn{{Name: "id"}},
		planOperation: "Join",
		planSources:   []*Table{left, right},
	}
	_, err := joined.TraceColumnLineage("id")
	if err == nil || !strings.Contains(err.Error(), "ambiguous source column") {
		t.Fatalf("error = %v, want ambiguous source column", err)
	}
}

func TestTraceColumnLineageValidatesRequestedOutput(t *testing.T) {
	table := &Table{columns: []TableColumn{{Name: "id"}}}
	if _, err := table.TraceColumnLineage("missing"); err == nil {
		t.Fatal("expected unknown output column error")
	}
	if _, err := table.TraceColumnLineage(""); err == nil {
		t.Fatal("expected empty column name error")
	}
	var nilTable *Table
	if _, err := nilTable.TraceColumnLineage("id"); err == nil {
		t.Fatal("expected nil table error")
	}
}
