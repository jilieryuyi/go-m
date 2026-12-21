package runtime

import (
	"fmt"
	"math/rand"
	"testing"
)

// makeExecutableJoinPlannerWorkload creates a complete equality graph whose
// relation statistics and physical tables describe the same data. Every
// relation owns uniquely named columns for its incident edges, so the real
// optimizer output can be consumed by the name-addressed Join pipeline.
func makeExecutableJoinPlannerWorkload(relationCount int) ([]*Table, []JoinOrderRelation, []JoinOrderPredicate, error) {
	tables := make([]*Table, relationCount)
	relations := make([]JoinOrderRelation, relationCount)
	predicates := make([]JoinOrderPredicate, 0, relationCount*(relationCount-1)/2)
	columns := make([][]string, relationCount)
	for left := 0; left < relationCount; left++ {
		for right := left + 1; right < relationCount; right++ {
			leftKey := fmt.Sprintf("r%d_to_r%d", left, right)
			rightKey := fmt.Sprintf("r%d_to_r%d", right, left)
			columns[left] = append(columns[left], leftKey)
			columns[right] = append(columns[right], rightKey)
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right,
				LeftKey: leftKey, RightKey: rightKey,
			})
		}
	}
	for relationIndex := range relations {
		distinct := make(map[string]uint64, len(columns[relationIndex]))
		maxFrequency := make(map[string]uint64, len(columns[relationIndex]))
		histograms := make(map[string][]uint64, len(columns[relationIndex]))
		schema := make([]TableColumn, len(columns[relationIndex]))
		for columnIndex, name := range columns[relationIndex] {
			schema[columnIndex] = TableColumn{Name: name}
			distinct[name] = 3
			maxFrequency[name] = 1
			histograms[name] = []uint64{1, 1, 1}
		}
		rows := make([]Value, 3)
		for rowIndex := range rows {
			fields := make([]RecordField, len(schema))
			for columnIndex, column := range schema {
				fields[columnIndex] = RecordField{
					Name: column.Name,
					Value: NumberFromInt64(int64(rowIndex + 1)),
				}
			}
			record, err := RecordValue(fields...)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("relation %d row %d: %w", relationIndex, rowIndex, err)
			}
			rows[rowIndex] = record
		}
		table, err := NewTable(schema, rows)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("relation %d table: %w", relationIndex, err)
		}
		tables[relationIndex] = table
		relations[relationIndex] = JoinOrderRelation{
			Name: fmt.Sprintf("relation_%d", relationIndex),
			Rows: 3,
			DistinctKeys: distinct,
			MaxKeyFrequency: maxFrequency,
			KeyFrequencyHistogram: histograms,
		}
	}
	return tables, relations, predicates, nil
}

func consumeExecutableJoinPipeline(table *Table) (int, error) {
	iterator, err := table.Iterate()
	if err != nil {
		return 0, err
	}
	count := 0
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			_ = iterator.Close()
			return count, nextErr
		}
		if !ok {
			break
		}
		count++
	}
	if err := iterator.Close(); err != nil {
		return count, err
	}
	return count, nil
}

// TestJoinOptimizerOutputBuildsAndExecutesRealPipeline closes the gap between
// planner-only tests and hand-authored pipeline-order tests: the selected order
// comes from OptimizeInnerJoinOrder and is consumed without rewriting it.
func TestJoinOptimizerOutputBuildsAndExecutesRealPipeline(t *testing.T) {
	for _, relationCount := range []int{3, 4, 5} {
		t.Run(fmt.Sprintf("relations_%d", relationCount), func(t *testing.T) {
			tables, relations, predicates, err := makeExecutableJoinPlannerWorkload(relationCount)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("optimize: %v", err)
			}
			if len(plan.RelationOrder) != relationCount {
				t.Fatalf("optimizer returned order %v, want %d relations", plan.RelationOrder, relationCount)
			}
			steps, err := BuildJoinOrderExecutionSteps(relations, predicates, plan)
			if err != nil {
				t.Fatalf("translate optimizer plan: %v", err)
			}
			if len(steps) != relationCount-1 {
				t.Fatalf("execution steps = %d, want %d", len(steps), relationCount-1)
			}
			assigned := make([]int, len(predicates))
			for stage, step := range steps {
				if step.Ordinal != stage+1 || step.RelationIndex != plan.RelationOrder[stage+1] {
					t.Fatalf("step %d does not follow optimizer order: %+v, plan=%v", stage, step, plan.RelationOrder)
				}
				for _, predicateIndex := range step.PredicateIndexes {
					if predicateIndex < 0 || predicateIndex >= len(assigned) {
						t.Fatalf("step %d has invalid predicate index %d", stage, predicateIndex)
					}
					assigned[predicateIndex]++
				}
			}
			for predicateIndex, count := range assigned {
				if count != 1 {
					t.Fatalf("predicate %d assigned %d times, want exactly once", predicateIndex, count)
				}
			}

			pipeline, err := BuildInnerJoinPipeline(tables, relations, predicates, plan)
			if err != nil {
				t.Fatalf("build pipeline from optimizer output: %v", err)
			}
			if pipeline.joinOrderExecution == nil {
				t.Fatal("pipeline did not retain its builder-produced execution descriptor")
			}
			if !equalJoinOrderRelationIndexes(pipeline.joinOrderExecution.RelationOrder, plan.RelationOrder) {
				t.Fatalf("pipeline descriptor order = %v, optimizer order = %v",
					pipeline.joinOrderExecution.RelationOrder, plan.RelationOrder)
			}
			if len(pipeline.joinOrderExecution.JoinNodeIDsInExecutionOrder) != relationCount-1 {
				t.Fatalf("descriptor Join node count = %d, want %d",
					len(pipeline.joinOrderExecution.JoinNodeIDsInExecutionOrder), relationCount-1)
			}
			actualRows, err := consumeExecutableJoinPipeline(pipeline)
			if err != nil {
				t.Fatalf("execute optimizer-built pipeline: %v", err)
			}
			if actualRows != 3 {
				t.Fatalf("pipeline returned %d rows, want 3", actualRows)
			}
		})
	}
}

// BenchmarkJoinOptimizerToExecutablePipeline measures the complete production
// hand-off: real subset-DP planning, execution-step translation, lazy pipeline
// construction, and row consumption. Input generation is outside the timer.
func BenchmarkJoinOptimizerToExecutablePipeline(b *testing.B) {
	for _, relationCount := range []int{3, 4, 5} {
		b.Run(fmt.Sprintf("relations_%d", relationCount), func(b *testing.B) {
			tables, relations, predicates, err := makeExecutableJoinPlannerWorkload(relationCount)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				plan, optimizeErr := OptimizeInnerJoinOrder(relations, predicates)
				if optimizeErr != nil {
					b.Fatal(optimizeErr)
				}
				pipeline, buildErr := BuildInnerJoinPipeline(tables, relations, predicates, plan)
				if buildErr != nil {
					b.Fatal(buildErr)
				}
				rows, executeErr := consumeExecutableJoinPipeline(pipeline)
				if executeErr != nil {
					b.Fatal(executeErr)
				}
				if rows != 3 {
					b.Fatalf("pipeline returned %d rows, want 3", rows)
				}
			}
		})
	}
}


// TestJoinOptimizerPipelineIsInvariantToPredicateInputOrder verifies that
// equality-edge enumeration order does not change the executable result. The
// optimizer is allowed to choose any cost-equivalent order, but every returned
// plan must remain executable and preserve the same matching row set.
func TestJoinOptimizerPipelineIsInvariantToPredicateInputOrder(t *testing.T) {
	const relationCount = 5
	const permutations = 32

	tables, relations, predicates, err := makeExecutableJoinPlannerWorkload(relationCount)
	if err != nil {
		t.Fatal(err)
	}
	baselinePlan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("baseline optimize: %v", err)
	}
	baselinePipeline, err := BuildInnerJoinPipeline(tables, relations, predicates, baselinePlan)
	if err != nil {
		t.Fatalf("baseline pipeline: %v", err)
	}
	baselineRows, err := consumeExecutableJoinPipeline(baselinePipeline)
	if err != nil {
		t.Fatalf("baseline execute: %v", err)
	}
	if baselineRows != 3 {
		t.Fatalf("baseline rows = %d, want 3", baselineRows)
	}

	random := rand.New(rand.NewSource(1716))
	for permutation := 0; permutation < permutations; permutation++ {
		shuffled := append([]JoinOrderPredicate(nil), predicates...)
		random.Shuffle(len(shuffled), func(i, j int) {
			shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
		})

		plan, optimizeErr := OptimizeInnerJoinOrder(relations, shuffled)
		if optimizeErr != nil {
			t.Fatalf("permutation %d optimize: %v", permutation, optimizeErr)
		}
		steps, stepsErr := BuildJoinOrderExecutionSteps(relations, shuffled, plan)
		if stepsErr != nil {
			t.Fatalf("permutation %d translate plan: %v", permutation, stepsErr)
		}
		assigned := make([]int, len(shuffled))
		for _, step := range steps {
			for _, predicateIndex := range step.PredicateIndexes {
				if predicateIndex < 0 || predicateIndex >= len(assigned) {
					t.Fatalf("permutation %d has invalid predicate index %d", permutation, predicateIndex)
				}
				assigned[predicateIndex]++
			}
		}
		for predicateIndex, count := range assigned {
			if count != 1 {
				t.Fatalf("permutation %d predicate %d assigned %d times, want exactly once",
					permutation, predicateIndex, count)
			}
		}

		pipeline, buildErr := BuildInnerJoinPipeline(tables, relations, shuffled, plan)
		if buildErr != nil {
			t.Fatalf("permutation %d build pipeline: %v", permutation, buildErr)
		}
		actualRows, executeErr := consumeExecutableJoinPipeline(pipeline)
		if executeErr != nil {
			t.Fatalf("permutation %d execute pipeline: %v", permutation, executeErr)
		}
		if actualRows != baselineRows {
			t.Fatalf("permutation %d returned %d rows, baseline returned %d",
				permutation, actualRows, baselineRows)
		}
	}
}
