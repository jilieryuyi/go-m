package semantic

import (
	"fmt"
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
