package runtime

import (
	"strconv"
	"testing"
)

var recordShapeBenchmarkSink Value

func benchmarkRecordShapeInput(count int) (Value, Value, Value, Value) {
	fields := make([]LazyRecordField, count)
	removeNames := make([]Value, 0, count/2)
	selectNames := make([]Value, 0, count/2)
	renamePairs := make([]Value, count)
	for i := 0; i < count; i++ {
		name := "field_" + strconv.Itoa(i)
		fields[i] = LazyRecordField{Name: name, Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})}
		if i%2 == 0 {
			removeNames = append(removeNames, TextValue(name))
		} else {
			selectNames = append(selectNames, TextValue(name))
		}
		renamePairs[i] = ListValue(TextValue(name), TextValue("renamed_"+strconv.Itoa(i)))
	}
	return lazyRecordValue(fields), ListValue(removeNames...), ListValue(selectNames...), ListValue(renamePairs...)
}

func BenchmarkRecordShapeOperations(b *testing.B) {
	for _, count := range []int{16, 256, 1024, 4096, 10000} {
		source, removeNames, selectNames, renamePairs := benchmarkRecordShapeInput(count)
		b.Run("RemoveFields/"+strconv.Itoa(count), func(b *testing.B) {
			args := []Value{source, removeNames, TextValue("Ignore")}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, err := recordRemoveFields(args, NewEvaluationContext())
				if err != nil {
					b.Fatal(err)
				}
				recordShapeBenchmarkSink = result
			}
		})
		b.Run("SelectFields/"+strconv.Itoa(count), func(b *testing.B) {
			args := []Value{source, selectNames, TextValue("Ignore")}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, err := recordSelectFields(args, NewEvaluationContext())
				if err != nil {
					b.Fatal(err)
				}
				recordShapeBenchmarkSink = result
			}
		})
		b.Run("RenameFields/"+strconv.Itoa(count), func(b *testing.B) {
			args := []Value{source, renamePairs}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, err := recordRenameFields(args, NewEvaluationContext())
				if err != nil {
					b.Fatal(err)
				}
				recordShapeBenchmarkSink = result
			}
		})
	}
}


func BenchmarkRecordReorderFields(b *testing.B) {
	for _, count := range []int{256, 1024, 4096, 10000} {
		sourceFields := make([]LazyRecordField, count)
		names := make([]Value, count)
		for i := 0; i < count; i++ {
			name := "field_" + strconv.Itoa(i)
			sourceFields[i] = LazyRecordField{Name:name, Thunk:NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })}
			names[i] = TextValue(name)
		}
		for i, j := 0, len(names)-1; i < j; i, j = i+1, j-1 { names[i], names[j] = names[j], names[i] }
		args := []Value{lazyRecordValue(sourceFields), ListValue(names...)}
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, err := reorderRecordFields(args, NewEvaluationContext())
				if err != nil { b.Fatal(err) }
				recordShapeBenchmarkSink = result
			}
		})
	}
}
