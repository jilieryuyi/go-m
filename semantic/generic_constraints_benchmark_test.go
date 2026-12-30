package semantic

import (
	"fmt"
	"strings"
	"testing"
)

func benchmarkGenericConstraintChain(size int) *GenericConstraintSet {
	constraints := NewGenericConstraintSet()
	_ = constraints.AddLowerBoundAt("T000000", primitive("number"), "benchmark.input")
	for index := 0; index+1 < size; index++ {
		_ = constraints.AddSubtypeRelation(
			fmt.Sprintf("T%06d", index),
			fmt.Sprintf("T%06d", index+1),
		)
	}
	return constraints
}

func benchmarkGenericConstraintLayered(size int) *GenericConstraintSet {
	constraints := NewGenericConstraintSet()
	_ = constraints.AddLowerBoundAt("Root", primitive("number"), "benchmark.input")
	previous := []string{"Root"}
	for layer := 0; layer < size; layer++ {
		left := fmt.Sprintf("L%06d", layer)
		right := fmt.Sprintf("R%06d", layer)
		next := fmt.Sprintf("N%06d", layer)
		for _, parent := range previous {
			_ = constraints.AddSubtypeRelation(parent, left)
			_ = constraints.AddSubtypeRelation(parent, right)
		}
		_ = constraints.AddSubtypeRelation(left, next)
		_ = constraints.AddSubtypeRelation(right, next)
		previous = []string{next}
	}
	return constraints
}

func benchmarkGenericConstraintCycles(size int) *GenericConstraintSet {
	constraints := NewGenericConstraintSet()
	_ = constraints.AddLowerBoundAt("C000000", primitive("number"), "benchmark.input")
	for index := 0; index < size; index++ {
		current := fmt.Sprintf("C%06d", index)
		next := fmt.Sprintf("C%06d", (index+1)%size)
		_ = constraints.AddSubtypeRelation(current, next)
	}
	return constraints
}

func benchmarkGenericConstraintFanout(size int) *GenericConstraintSet {
	constraints := NewGenericConstraintSet()
	_ = constraints.AddLowerBoundAt("F000000", primitive("number"), "benchmark.input")
	for index := 0; index < size; index++ {
		from := fmt.Sprintf("F%06d", index)
		for _, offset := range []int{1, 3, 7, 13} {
			to := fmt.Sprintf("F%06d", (index+offset)%size)
			_ = constraints.AddSubtypeRelation(from, to)
		}
	}
	return constraints
}

// benchmarkGenericConstraintSparse builds a large relation graph with a small
// evidence-bearing component. Most arcs are unreachable from any bound and
// should not be seeded into the propagation worklist.
func benchmarkGenericConstraintSparse(active, isolated int) *GenericConstraintSet {
	constraints := benchmarkGenericConstraintChain(active)
	for index := 0; index < isolated; index++ {
		from := fmt.Sprintf("I%06d", index)
		to := fmt.Sprintf("I%06d", index+1)
		_ = constraints.AddSubtypeRelation(from, to)
	}
	return constraints
}

func BenchmarkGenericConstraintSolve(b *testing.B) {
	cases := []struct {
		name string
		build func() *GenericConstraintSet
	}{
		{name: "chain/64", build: func() *GenericConstraintSet { return benchmarkGenericConstraintChain(64) }},
		{name: "chain/512", build: func() *GenericConstraintSet { return benchmarkGenericConstraintChain(512) }},
		{name: "chain/2048", build: func() *GenericConstraintSet { return benchmarkGenericConstraintChain(2048) }},
		{name: "layered/64", build: func() *GenericConstraintSet { return benchmarkGenericConstraintLayered(64) }},
		{name: "layered/256", build: func() *GenericConstraintSet { return benchmarkGenericConstraintLayered(256) }},
		{name: "cycle/64", build: func() *GenericConstraintSet { return benchmarkGenericConstraintCycles(64) }},
		{name: "cycle/512", build: func() *GenericConstraintSet { return benchmarkGenericConstraintCycles(512) }},
		{name: "fanout/256", build: func() *GenericConstraintSet { return benchmarkGenericConstraintFanout(256) }},
		{name: "fanout/2048", build: func() *GenericConstraintSet { return benchmarkGenericConstraintFanout(2048) }},
		{name: "sparse/active-64-isolated-4096", build: func() *GenericConstraintSet { return benchmarkGenericConstraintSparse(64, 4096) }},
	}
	for _, benchmark := range cases {
		b.Run(benchmark.name, func(b *testing.B) {
			constraints := benchmark.build()
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				if _, err := constraints.Solve(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}


func benchmarkFingerprintType(depth int) Type {
	result := primitive("number")
	for index := 0; index < depth; index++ {
		result = Type{
			Kind: TypeRecord,
			Fields: []TypeField{
				{Name: fmt.Sprintf("left_%d", index), Type: result},
				{Name: fmt.Sprintf("right_%d", index), Type: Type{Kind: TypeList, Item: typePointer(primitive("text"))}},
			},
			Open: index%2 == 0,
		}
	}
	return result
}

func BenchmarkTypeFingerprint(b *testing.B) {
	for _, depth := range []int{4, 16, 64} {
		typ := benchmarkFingerprintType(depth)
		b.Run(fmt.Sprintf("encoding/depth-%d", depth), func(b *testing.B) {
			b.ReportAllocs()
			for index := 0; index < b.N; index++ { _ = encodeTypeFingerprint(typ) }
		})
		b.Run(fmt.Sprintf("diagnostic-string/depth-%d", depth), func(b *testing.B) {
			b.ReportAllocs()
			for index := 0; index < b.N; index++ { _ = typ.String() }
		})
	}
}

func BenchmarkGenericConstraintFingerprint(b *testing.B) {
	for _, count := range []int{8, 64, 256} {
		for _, withProvenance := range []bool{false, true} {
			name := "without-provenance"
			if withProvenance {
				name = "with-provenance"
			}
			b.Run(fmt.Sprintf("variables-%d/%s", count, name), func(b *testing.B) {
				constraints := NewGenericConstraintSet()
				for index := 0; index < count; index++ {
					variable := fmt.Sprintf("T%04d", index)
					bound := Type{Kind: TypeRecord, Fields: []TypeField{
						{Name: "id", Type: primitive("number")},
						{Name: "payload", Type: benchmarkFingerprintType(4)},
					}}
					if withProvenance {
						_ = constraints.AddLowerBoundAt(variable, bound, "benchmark.argument")
					} else {
						_ = constraints.AddLowerBound(variable, bound)
					}
					_ = constraints.AddUpperBound(variable, AnyType())
				}
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					_ = constraints.Fingerprint()
				}
			})
		}
	}
}

func BenchmarkGenericConstraintFingerprintRelations(b *testing.B) {
	for _, count := range []int{64, 256, 1024} {
		for _, reverse := range []bool{false, true} {
			name := "sorted"
			if reverse {
				name = "reverse"
			}
			b.Run(fmt.Sprintf("%s/%d", name, count), func(b *testing.B) {
				constraints := NewGenericConstraintSet()
				for index := 0; index < count; index++ {
					position := index
					if reverse {
						position = count - index - 1
					}
					sub := fmt.Sprintf("T%04d", position)
					super := fmt.Sprintf("T%04d", position+1)
					if err := constraints.AddSubtypeRelation(sub, super); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					_ = constraints.Fingerprint()
				}
			})
		}
	}
}

func BenchmarkGenericBoundLookup(b *testing.B) {
	for _, count := range []int{8, 64, 256} {
		bounds := make([]Type, count)
		for index := range bounds {
			bounds[index] = Type{
				Kind: TypeRecord,
				Fields: []TypeField{
					{Name: "id", Type: primitive("number")},
					{Name: "payload", Type: benchmarkFingerprintType(4)},
					{Name: "slot", Type: primitive(fmt.Sprintf("type_%d", index))},
				},
			}
		}
		candidate := cloneType(bounds[count-1])
		index := newGenericBoundIndex(bounds)
		b.Run(fmt.Sprintf("linear/%d", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				_ = genericBoundKey(bounds, candidate)
			}
		})
		b.Run(fmt.Sprintf("indexed/%d", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				_ = index.key(candidate)
			}
		})
		b.Run(fmt.Sprintf("append-linear/%d", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				_, _ = appendUniqueGenericType(bounds, candidate)
			}
		})
		b.Run(fmt.Sprintf("append-indexed/%d", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				_, _ = appendUniqueGenericTypeIndexed(bounds, candidate, index)
			}
		})
	}
}


func BenchmarkCombineGenericBoundSources(b *testing.B) {
	cases := []struct {
		name, first, second string
	}{
		{name:"same-single", first:"argument.record.field", second:"argument.record.field"},
		{name:"two-single", first:"argument.record.field", second:"result.value"},
		{name:"compound", first:"argument.a; argument.b; argument.c; argument.d", second:"argument.b; result.value"},
	}
	for _, count := range []int{16, 64, 256} {
		first := make([]string, count)
		second := make([]string, count)
		for index := 0; index < count; index++ {
			first[index] = fmt.Sprintf("argument.%04d", index)
			second[index] = fmt.Sprintf("argument.%04d", index+count/2)
		}
		cases = append(cases, struct {
			name, first, second string
		}{
			name: fmt.Sprintf("canonical-list-%d", count),
			first: strings.Join(first, "; "),
			second: strings.Join(second, "; "),
		})
	}
	for _, benchmark := range cases {
		b.Run(benchmark.name+"/optimized",func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration:=0; iteration<b.N; iteration++ {
				_ = combineGenericBoundSources(benchmark.first,benchmark.second)
			}
		})
		b.Run(benchmark.name+"/reference",func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration:=0; iteration<b.N; iteration++ {
				_ = referenceNormalizeBoundSources(benchmark.first,benchmark.second)
			}
		})
	}
}


func benchmarkGenericConstraintSCCDiamond(componentCount int) *GenericConstraintSet {
	constraints := NewGenericConstraintSet()
	for component := 0; component < componentCount; component++ {
		for offset := 0; offset < 4; offset++ {
			from := fmt.Sprintf("S%06d_%d", component, offset)
			to := fmt.Sprintf("S%06d_%d", component, (offset+1)%4)
			_ = constraints.AddSubtypeRelation(from,to)
		}
		if component+1 < componentCount {
			current := fmt.Sprintf("S%06d_0",component)
			next := fmt.Sprintf("S%06d_0",component+1)
			_ = constraints.AddSubtypeRelation(current,next)
			_ = constraints.AddSubtypeRelation(
				fmt.Sprintf("S%06d_2",component),
				fmt.Sprintf("S%06d_1",component+1),
			)
		}
	}
	_ = constraints.AddLowerBoundAt("S000000_0",primitive("number"),"benchmark.lower")
	last := fmt.Sprintf("S%06d_3",componentCount-1)
	_ = constraints.AddUpperBoundAt(last,AnyType(),"benchmark.upper")
	return constraints
}

func BenchmarkGenericConstraintSolveSCCDiamond(b *testing.B) {
	for _, count := range []int{8,32,128,512} {
		b.Run(fmt.Sprintf("components-%d",count),func(b *testing.B) {
			constraints := benchmarkGenericConstraintSCCDiamond(count)
			b.ReportAllocs()
			b.ResetTimer()
			for iteration:=0; iteration<b.N; iteration++ {
				if _,err:=constraints.Solve(); err!=nil { b.Fatal(err) }
			}
		})
	}
}


// benchmarkGenericConstraintDenseSCCDAG creates a chain of strongly connected
// components with a complete bipartite edge set between adjacent components.
// Cross-component edges are dense but strictly forward, so they do not merge
// the SCCs. This isolates the cost of scheduling and propagating across a
// dense condensation DAG.
func benchmarkGenericConstraintDenseSCCDAG(componentCount int) *GenericConstraintSet {
	const width = 4
	constraints := NewGenericConstraintSet()
	for component := 0; component < componentCount; component++ {
		for offset := 0; offset < width; offset++ {
			from := fmt.Sprintf("D%06d_%d", component, offset)
			to := fmt.Sprintf("D%06d_%d", component, (offset+1)%width)
			_ = constraints.AddSubtypeRelation(from, to)
		}
		if component+1 == componentCount {
			continue
		}
		for fromOffset := 0; fromOffset < width; fromOffset++ {
			for toOffset := 0; toOffset < width; toOffset++ {
				from := fmt.Sprintf("D%06d_%d", component, fromOffset)
				to := fmt.Sprintf("D%06d_%d", component+1, toOffset)
				_ = constraints.AddSubtypeRelation(from, to)
			}
		}
	}
	_ = constraints.AddLowerBoundAt("D000000_0", primitive("number"), "benchmark.dense.lower")
	last := fmt.Sprintf("D%06d_3", componentCount-1)
	_ = constraints.AddUpperBoundAt(last, AnyType(), "benchmark.dense.upper")
	return constraints
}

func BenchmarkGenericConstraintSolveDenseSCCDAG(b *testing.B) {
	for _, count := range []int{8, 32, 128, 256} {
		b.Run(fmt.Sprintf("components-%d/complete-adjacent-links", count), func(b *testing.B) {
			constraints := benchmarkGenericConstraintDenseSCCDAG(count)
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				if _, err := constraints.Solve(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}


func BenchmarkGenericConstraintSolveManySingletonSCCs(b *testing.B) {
	for _, count := range []int{256, 1024, 4096} {
		b.Run(fmt.Sprintf("components-%d", count), func(b *testing.B) {
			constraints := benchmarkGenericConstraintChain(count)
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				if _, err := constraints.Solve(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}


func benchmarkGenericConstraintDenseSingleSCC(size int) *GenericConstraintSet {
	constraints := NewGenericConstraintSet()
	for index := 0; index < size; index++ {
		from := fmt.Sprintf("D%06d", index)
		for _, offset := range []int{1, 2, 7, 19} {
			to := fmt.Sprintf("D%06d", (index+offset)%size)
			_ = constraints.AddSubtypeRelation(from, to)
		}
	}
	_ = constraints.AddLowerBoundAt("D000000", primitive("number"), "benchmark.lower")
	_ = constraints.AddUpperBoundAt(fmt.Sprintf("D%06d", size/2), AnyType(), "benchmark.upper")
	return constraints
}

func BenchmarkGenericConstraintSolveDenseSingleSCC(b *testing.B) {
	for _, size := range []int{64, 256, 1024} {
		b.Run(fmt.Sprintf("nodes-%d", size), func(b *testing.B) {
			constraints := benchmarkGenericConstraintDenseSingleSCC(size)
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				if _, err := constraints.Solve(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}


// BenchmarkGenericConstraintEvidenceRelationLookup isolates diagnostic
// materialization for long propagated paths in a large relation set. The
// indexed variant builds the relation index once and reuses it for both sides
// of a conflict, matching Solve's diagnostic path.
func BenchmarkGenericConstraintEvidenceRelationLookup(b *testing.B) {
	const relationCount = 4096
	const pathLength = 64
	relations := make([]GenericTypeRelation, 0, relationCount)
	for index := 0; index < relationCount; index++ {
		relations = append(relations, GenericTypeRelation{
			Sub: fmt.Sprintf("T%05d", index),
			Super: fmt.Sprintf("T%05d", index+1),
			ID: fmt.Sprintf("relation-%05d", index),
		})
	}
	steps := make([]string, pathLength+1)
	for index := range steps {
		steps[index] = fmt.Sprintf("T%05d", index)
	}
	propagationPath := strings.Join(steps, " -> ")
	b.Run("linear-scan-per-evidence", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for iteration := 0; iteration < b.N; iteration++ {
			_ = genericConstraintEvidence(primitive("number"), "argument", propagationPath, "lower", relations...)
			_ = genericConstraintEvidence(primitive("text"), "result", propagationPath, "upper", relations...)
		}
	})
	b.Run("shared-index", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for iteration := 0; iteration < b.N; iteration++ {
			index := indexGenericConstraintRelations(relations)
			_ = genericConstraintEvidenceWithIndex(primitive("number"), "argument", propagationPath, "lower", index)
			_ = genericConstraintEvidenceWithIndex(primitive("text"), "result", propagationPath, "upper", index)
		}
	})
}
