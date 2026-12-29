package runtime

import "testing"

func BenchmarkBuildInnerJoinPipelineOptimizedOrder(b *testing.B) {
	const rowCount = 256
	makeTable := func(columns []string) *Table {
		b.Helper()
		schema := make([]TableColumn, len(columns))
		rows := make([]Value, rowCount)
		for i, name := range columns { schema[i] = TableColumn{Name:name} }
		for rowIndex := 0; rowIndex < rowCount; rowIndex++ {
			fields := make([]RecordField, len(columns))
			for columnIndex, name := range columns {
				fields[columnIndex] = RecordField{Name:name, Value:NumberFromInt64(int64(rowIndex))}
			}
			row, err := RecordValue(fields...)
			if err != nil { b.Fatal(err) }
			rows[rowIndex] = row
		}
		table, err := NewTable(schema, rows)
		if err != nil { b.Fatal(err) }
		return table
	}
	tables := []*Table{
		makeTable([]string{"a_b","a_c"}),
		makeTable([]string{"b_a","b_c"}),
		makeTable([]string{"c_a","c_b"}),
	}
	relations := []JoinOrderRelation{{Name:"A"},{Name:"B"},{Name:"C"}}
	predicates := []JoinOrderPredicate{
		{LeftRelation:0,RightRelation:1,LeftKey:"a_b",RightKey:"b_a"},
		{LeftRelation:0,RightRelation:2,LeftKey:"a_c",RightKey:"c_a"},
		{LeftRelation:1,RightRelation:2,LeftKey:"b_c",RightKey:"c_b"},
	}
	plan := JoinOrderPlan{RelationOrder:[]int{2,1,0}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pipeline, err := BuildInnerJoinPipeline(tables, relations, predicates, plan)
		if err != nil { b.Fatal(err) }
		if _, err := pipeline.CountRows(NewEvaluationContext()); err != nil { b.Fatal(err) }
	}
}
