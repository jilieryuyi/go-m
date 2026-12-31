package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

func TestBuildGroupColumnLineageBatchesAndIsolatesDependencies(t *testing.T) {
	keys := []string{"region"}
	aggregations := []TableAggregation{
		{Name:"total", InputColumns:[]string{"amount", "tax"}},
		{Name:"count", InputColumns:[]string{"id"}},
		{Name:"ignored"},
	}
	lineage := buildGroupColumnLineage(keys, aggregations)
	if len(lineage) != 3 {
		t.Fatalf("lineage count = %d, want 3", len(lineage))
	}
	if !reflect.DeepEqual(lineage[1].SourceColumns, []string{"amount", "tax"}) ||
		!reflect.DeepEqual(lineage[2].SourceColumns, []string{"id"}) {
		t.Fatalf("aggregate dependencies = %#v", lineage)
	}
	if cap(lineage[1].SourceColumns) != len(lineage[1].SourceColumns) ||
		cap(lineage[2].SourceColumns) != len(lineage[2].SourceColumns) {
		t.Fatalf("dependency slices are not capacity-clipped: %#v %#v", lineage[1].SourceColumns, lineage[2].SourceColumns)
	}
	lineage[1].SourceColumns[0] = "changed"
	lineage[1].SourceColumns = append(lineage[1].SourceColumns, "appended")
	if aggregations[0].InputColumns[0] != "amount" || lineage[2].SourceColumns[0] != "id" {
		t.Fatal("group lineage aliases its input or adjacent dependency storage")
	}
}

func TestBuildExpandColumnLineageBatchesAndIsolatesPaths(t *testing.T) {
	columns := []TableColumn{{Name:"id"}, {Name:"details"}, {Name:"tail"}}
	outputs := []string{"first", "second"}
	fields := []string{"A", "B"}
	lineage := buildExpandColumnLineage(columns, "details", outputs, fields, "ExpandRecordColumn")
	if len(lineage) != 4 {
		t.Fatalf("lineage count = %d, want 4", len(lineage))
	}
	if lineage[1].SourcePath[0] != "A" || lineage[2].SourcePath[0] != "B" {
		t.Fatalf("expanded paths = %#v, want A and B", lineage)
	}
	if cap(lineage[1].SourcePath) != 1 || cap(lineage[2].SourcePath) != 1 {
		t.Fatalf("expanded paths must have isolated capacity: %d %d", cap(lineage[1].SourcePath), cap(lineage[2].SourcePath))
	}
	lineage[1].SourcePath[0] = "changed"
	lineage[1].SourcePath = append(lineage[1].SourcePath, "appended")
	if fields[0] != "A" || lineage[2].SourcePath[0] != "B" {
		t.Fatal("expanded lineage aliases input or adjacent path storage")
	}
}

func BenchmarkGroupAndExpandLineageWide(b *testing.B) {
	const width = 128
	keys := []string{"key"}
	aggregations := make([]TableAggregation, width)
	columns := make([]TableColumn, width+1)
	columns[0] = TableColumn{Name:"details"}
	outputs := make([]string, width)
	fields := make([]string, width)
	for i := 0; i < width; i++ {
		name := fmt.Sprintf("column_%03d", i)
		aggregations[i] = TableAggregation{Name:"aggregate_"+name, InputColumns:[]string{name, "key"}}
		columns[i+1] = TableColumn{Name:name}
		outputs[i] = "expanded_"+name
		fields[i] = name
	}
	b.Run("group", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			lineage := buildGroupColumnLineage(keys, aggregations)
			if len(lineage) != width+1 { b.Fatalf("lineage width = %d", len(lineage)) }
		}
	})
	b.Run("expand", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			lineage := buildExpandColumnLineage(columns, "details", outputs, fields, "ExpandTableColumn")
			if len(lineage) != width { b.Fatalf("lineage width = %d", len(lineage)) }
		}
	})
}
