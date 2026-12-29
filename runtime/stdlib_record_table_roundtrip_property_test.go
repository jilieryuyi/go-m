package runtime

import (
	"fmt"
	"math/rand"
	"testing"
)

// This corpus extends the primitive generated round-trip test with M record
// field names and text values that exercise UTF-8, combining sequences,
// punctuation, whitespace, and case-sensitive identity.
func TestRecordTableRoundTripDeterministicUnicodeCorpus(t *testing.T) {
	rng := rand.New(rand.NewSource(122))
	fieldNameBases := []string{
		"字段", "Δelta", "é", "e\u0301", "emoji_😀",
		"dot.name", "line\nbreak", "tab\tname", "Name", "name",
	}
	textValues := []string{
		"", "普通文本", "🙂🚀", "e\u0301 / é", "line1\nline2",
		"tab\tvalue", "quote: \"double\" and 'single'", "slash: \\",
		"零值与空值", "العربية", "日本語", "한국어",
	}

	for sample := 0; sample < 96; sample++ {
		fieldCount := rng.Intn(21)
		fields := make([]RecordField, fieldCount)
		for fieldIndex := range fields {
			base := fieldNameBases[rng.Intn(len(fieldNameBases))]
			name := fmt.Sprintf("%s_%02d", base, fieldIndex)
			var value Value
			switch rng.Intn(5) {
			case 0:
				value = NullValue()
			case 1:
				value = LogicalValue(rng.Intn(2) == 1)
			case 2:
				value = NumberFromInt64(int64(rng.Intn(200001) - 100000))
			default:
				value = TextValue(textValues[rng.Intn(len(textValues))])
			}
			fields[fieldIndex] = RecordField{Name: name, Value: value}
		}

		original, err := RecordValue(fields...)
		if err != nil {
			t.Fatalf("sample %d construct: %v", sample, err)
		}
		tableValue, err := recordToTable([]Value{original}, NewEvaluationContext())
		if err != nil {
			t.Fatalf("sample %d Record.ToTable: %v", sample, err)
		}
		converted, err := recordFromTable([]Value{tableValue}, NewEvaluationContext())
		if err != nil {
			t.Fatalf("sample %d Record.FromTable: %v", sample, err)
		}
		if got, want := converted.String(), original.String(); got != want {
			t.Fatalf("sample %d Unicode round trip = %s, want %s", sample, got, want)
		}
		if len(converted.record) != len(original.record) {
			t.Fatalf("sample %d field count = %d, want %d", sample, len(converted.record), len(original.record))
		}
		for i := range original.record {
			if converted.record[i].Name != original.record[i].Name {
				t.Fatalf("sample %d field %d name = %q, want %q", sample, i, converted.record[i].Name, original.record[i].Name)
			}
		}
	}
}
