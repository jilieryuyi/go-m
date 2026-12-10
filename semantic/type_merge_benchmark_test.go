package semantic

import (
	"fmt"
	"testing"
)

var recordMergeBenchmarkFinish func([]Type) Type

func benchmarkRecordPair(size int) (Type, Type) {
	left := Type{Kind: TypeRecord}
	right := Type{Kind: TypeRecord}
	for index := 0; index < size; index++ {
		left.Fields = append(left.Fields, TypeField{
			Name: fmt.Sprintf("field-%d", index),
			Type: primitive("number"),
		})
		right.Fields = append(right.Fields, TypeField{
			Name: fmt.Sprintf("field-%d", index+size/2),
			Type: primitive("text"),
		})
	}
	return left, right
}

func BenchmarkRecordMergePreparation(b *testing.B) {
	for _, size := range []int{4, 8, 9, 32, 64, 65, 128} {
		left, right := benchmarkRecordPair(size)
		b.Run(fmt.Sprintf("small/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				_, _, finish := prepareSmallRecordMerge(left, right)
				recordMergeBenchmarkFinish = finish
			}
		})
		b.Run(fmt.Sprintf("indexed/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				_, _, finish := prepareIndexedRecordMerge(left, right)
				recordMergeBenchmarkFinish = finish
			}
		})
	}
}


var recordMergeBenchmarkResult Type

func BenchmarkRecordMergeComplete(b *testing.B) {
	for _, size := range []int{9, 32, 64, 65, 128, 129, 256, 257} {
		left, right := benchmarkRecordPair(size)
		_, children, _ := prepareIndexedRecordMerge(left, right)
		results := make([]Type, len(children))
		for index := range results {
			results[index] = primitive("number")
		}
		b.Run(fmt.Sprintf("indexed/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				_, _, finish := prepareIndexedRecordMerge(left, right)
				recordMergeBenchmarkResult = finish(results)
			}
		})
	}
}
