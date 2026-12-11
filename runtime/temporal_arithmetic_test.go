package runtime

import (
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/token"
)

func temporalValueForArithmeticTest(t *testing.T, value Temporal) Value {
	t.Helper()
	result, err := TemporalValue(value)
	if err != nil { t.Fatal(err) }
	return result
}

func durationValueForArithmeticTest(t *testing.T, seconds *big.Rat) Value {
	t.Helper()
	duration, err := DurationFromSeconds(seconds)
	if err != nil { t.Fatal(err) }
	result, err := DurationValue(duration)
	if err != nil { t.Fatal(err) }
	return result
}

func TestDateTimeZoneComparisonUsesAbsoluteInstantAcrossOffsets(t *testing.T) {
	cases := []struct { left, right string; want int }{
		{"2024-01-01T12:00:00+08:00", "2024-01-01T04:00:00Z", 0},
		{"2024-01-01T12:00:00+08:00", "2024-01-01T05:00:00Z", -1},
		{"2024-01-01T12:00:00-05:00", "2024-01-01T16:00:00Z", 1},
	}
	for _, test := range cases {
		left, err := ParseDateTimeZoneText(test.left); if err != nil { t.Fatal(err) }
		right, err := ParseDateTimeZoneText(test.right); if err != nil { t.Fatal(err) }
		comparison, err := compareTemporalValues(temporalValueForArithmeticTest(t,left), temporalValueForArithmeticTest(t,right))
		if err != nil || comparison != test.want { t.Errorf("%s compared with %s = %d, %v; want %d",test.left,test.right,comparison,err,test.want) }
	}
}

func TestDateTimeComparisonUsesWallClockFields(t *testing.T) {
	west, err := NewDateTime(time.Date(2024, 3, 1, 12, 0, 0, 0, time.FixedZone("west",-5*3600)))
	if err != nil { t.Fatal(err) }
	east, err := NewDateTime(time.Date(2024, 3, 1, 12, 0, 0, 0, time.FixedZone("east",8*3600)))
	if err != nil { t.Fatal(err) }
	comparison, err := compareTemporalValues(temporalValueForArithmeticTest(t,west),temporalValueForArithmeticTest(t,east))
	if err != nil || comparison != 0 { t.Fatalf("same DateTime wall clock comparison = %d, %v",comparison,err) }
}

func TestTemporalDifferenceIsAntisymmetricAcrossDomains(t *testing.T) {
	cases := []struct { name string; left, right Temporal }{
		{"date", mustTemporal(t)(NewDate(2024,time.March,2)), mustTemporal(t)(NewDate(2024,time.March,1))},
		{"datetime", mustTemporal(t)(NewDateTime(time.Date(2024,3,2,1,2,3,4,time.UTC))), mustTemporal(t)(NewDateTime(time.Date(2024,3,1,1,2,3,4,time.UTC)))},
		{"datetimezone", mustTemporal(t)(ParseDateTimeZoneText("2024-03-02T01:02:03.000000004+08:00")), mustTemporal(t)(ParseDateTimeZoneText("2024-03-01T01:02:03.000000004-05:00"))},
		{"time", mustTemporal(t)(NewTime(1,0,0,0)), mustTemporal(t)(NewTime(0,0,0,0))},
	}
	for _, test := range cases {
		forward, err := temporalDifference(test.left,test.right); if err != nil { t.Fatalf("%s forward: %v",test.name,err) }
		reverse, err := temporalDifference(test.right,test.left); if err != nil { t.Fatalf("%s reverse: %v",test.name,err) }
		f,_:=forward.Seconds(); r,_:=reverse.Seconds()
		if new(big.Rat).Add(f,r).Sign()!=0 { t.Errorf("%s difference is not antisymmetric: %s and %s",test.name,f,r) }
	}
}

func TestTemporalDifferenceRejectsDifferentDomains(t *testing.T) {
	date,_:=NewDate(2024,time.January,1)
	datetime,_:=NewDateTime(time.Date(2024,1,1,0,0,0,0,time.UTC))
	if _,err:=temporalDifference(date,datetime); err==nil { t.Fatal("subtracted Date and DateTime") }
	if _,err:=compareTemporalValues(temporalValueForArithmeticTest(t,date),temporalValueForArithmeticTest(t,datetime)); err==nil { t.Fatal("compared Date and DateTime") }
}

func TestTemporalDifferenceRejectsInvalidOperands(t *testing.T) {
	valid := mustTemporal(t)(NewDate(2024, time.January, 1))
	invalid := Temporal{}

	for _, pair := range [][2]Temporal{
		{invalid, invalid},
		{invalid, valid},
		{valid, invalid},
	} {
		if _, err := temporalDifference(pair[0], pair[1]); !errors.Is(err, ErrTypeMismatch) {
			t.Errorf("temporalDifference(%v, %v) error = %v, want ErrTypeMismatch", pair[0], pair[1], err)
		}
	}
}

func TestTemporalShiftRejectsInvalidOperand(t *testing.T) {
	delta, err := DurationFromSeconds(big.NewRat(1, 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := temporalFromShift(Temporal{}, delta, 1); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("temporalFromShift error = %v, want ErrTypeMismatch", err)
	}
}

func TestDurationArithmeticExactScalingAndRatio(t *testing.T) {
	oneAndHalf := durationValueForArithmeticTest(t, big.NewRat(3, 2))
	two := NumberValue(big.NewRat(2, 1))

	doubled, err := evaluateArithmetic(token.Star, oneAndHalf, two)
	if err != nil { t.Fatal(err) }
	got, ok := doubled.Duration()
	if !ok { t.Fatalf("scaled result is not a duration: %s", doubled) }
	seconds, _ := got.Seconds()
	if seconds.Cmp(big.NewRat(3, 1)) != 0 { t.Fatalf("1.5s * 2 = %s, want 3", seconds) }

	scaled, err := evaluateArithmetic(token.Star, two, oneAndHalf)
	if err != nil { t.Fatal(err) }
	got, ok = scaled.Duration()
	if !ok { t.Fatalf("commuted scaled result is not a duration: %s", scaled) }
	seconds, _ = got.Seconds()
	if seconds.Cmp(big.NewRat(3, 1)) != 0 { t.Fatalf("2 * 1.5s = %s, want 3", seconds) }

	quotient, err := evaluateArithmetic(token.Slash, oneAndHalf, two)
	if err != nil { t.Fatal(err) }
	gotDuration, ok := quotient.Duration()
	if !ok { t.Fatalf("duration / number result is not a duration: %s", quotient) }
	seconds, _ = gotDuration.Seconds()
	if seconds.Cmp(big.NewRat(3, 4)) != 0 { t.Fatalf("1.5s / 2 = %s, want 3/4", seconds) }

	ratio, err := evaluateArithmetic(token.Slash, oneAndHalf, durationValueForArithmeticTest(t, big.NewRat(1, 2)))
	if err != nil { t.Fatal(err) }
	number, ok := ratio.Number()
	if !ok || number.Cmp(big.NewRat(3, 1)) != 0 { t.Fatalf("1.5s / 0.5s = %s, want 3", ratio) }
}

func TestDurationArithmeticRejectsDivisionByZero(t *testing.T) {
	duration := durationValueForArithmeticTest(t, big.NewRat(1, 1))
	zeroNumber := NumberValue(new(big.Rat))
	zeroDuration := durationValueForArithmeticTest(t, new(big.Rat))

	if _, err := evaluateArithmetic(token.Slash, duration, zeroNumber); !errors.Is(err, ErrDivisionByZero) {
		t.Fatalf("duration / zero number error = %v, want ErrDivisionByZero", err)
	}
	if _, err := evaluateArithmetic(token.Slash, duration, zeroDuration); !errors.Is(err, ErrDivisionByZero) {
		t.Fatalf("duration / zero duration error = %v, want ErrDivisionByZero", err)
	}
}

func TestTemporalArithmeticPreservesDateTimeZoneOffsetAcrossDateBoundary(t *testing.T) {
	base := mustTemporal(t)(ParseDateTimeZoneText("2024-03-10T23:59:59.999999999-05:00"))
	value := temporalValueForArithmeticTest(t, base)
	delta := durationValueForArithmeticTest(t, big.NewRat(1, 1_000_000_000))

	result, err := evaluateArithmetic(token.Plus, value, delta)
	if err != nil { t.Fatal(err) }
	got, ok := result.Temporal()
	if !ok { t.Fatalf("result is not temporal: %s", result) }
	if want := "2024-03-11T00:00:00-05:00"; got.String() != want {
		t.Fatalf("offset-preserving boundary shift = %s, want %s", got, want)
	}
	if got.Kind() != TemporalDateTimeZone { t.Fatalf("result kind = %v, want DateTimeZone", got.Kind()) }
}

func TestDateTimeZoneDurationArithmeticPreservesOffsetAndNanoseconds(t *testing.T) {
	base,err:=ParseDateTimeZoneText("2024-01-01T00:00:00.000000001-03:30");if err!=nil{t.Fatal(err)}
	value:=temporalValueForArithmeticTest(t,base)
	plus:=durationValueForArithmeticTest(t,big.NewRat(1,1_000_000_000))
	result,err:=evaluateArithmetic(token.Plus,value,plus);if err!=nil{t.Fatal(err)}
	got,ok:=result.Temporal()
	if !ok||got.String()!="2024-01-01T00:00:00.000000002-03:30"{t.Fatalf("add 1ns = %s",result)}
	minus:=durationValueForArithmeticTest(t,big.NewRat(-2,1_000_000_000))
	result,err=evaluateArithmetic(token.Plus,value,minus);if err!=nil{t.Fatal(err)}
	got,ok=result.Temporal()
	if !ok||got.String()!="2023-12-31T23:59:59.999999999-03:30"{t.Fatalf("add negative 2ns = %s",result)}
}

func TestTemporalArithmeticRejectsSubNanosecondShift(t *testing.T) {
	date,_:=NewDate(2024,time.January,1)
	value:=temporalValueForArithmeticTest(t,date)
	third:=durationValueForArithmeticTest(t,big.NewRat(1,3_000_000_000))
	if _,err:=evaluateArithmetic(token.Plus,value,third);err==nil { t.Fatal("accepted duration below nanosecond precision") }
}


// P10-2146: equality and ordering for DateTimeZone share instant semantics.
func TestDateTimeZoneEqualityAndOrderingUseAbsoluteInstant(t *testing.T) {
	tests := []struct {
		name, source, want string
	}{
		{
			name: "same instant with different offsets is equal",
			source: `DateTimeZone.FromText("2024-01-01T12:00:00+08:00") = DateTimeZone.FromText("2024-01-01T04:00:00Z")`,
			want: "true",
		},
		{
			name: "same instant is not unequal",
			source: `DateTimeZone.FromText("2024-01-01T12:00:00+08:00") <> DateTimeZone.FromText("2024-01-01T04:00:00Z")`,
			want: "false",
		},
		{
			name: "earlier instant sorts before later instant",
			source: `DateTimeZone.FromText("2024-01-01T12:00:00+08:00") < DateTimeZone.FromText("2024-01-01T05:00:00Z")`,
			want: "true",
		},
		{
			name: "same instant is not greater",
			source: `DateTimeZone.FromText("2024-01-01T12:00:00+08:00") > DateTimeZone.FromText("2024-01-01T04:00:00Z")`,
			want: "false",
		},
		{
			name: "List.Distinct deduplicates equal instants",
			source: `List.Count(List.Distinct({DateTimeZone.FromText("2024-01-01T12:00:00+08:00"), DateTimeZone.FromText("2024-01-01T04:00:00Z"), DateTimeZone.FromText("2024-01-01T05:00:00Z")}))`,
			want: "2",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestDateTimeZoneEqualityAndOrderingAgreeOnInstantIdentity(t *testing.T) {
	pairs := [][2]string{
		{"2024-01-01T12:00:00+08:00", "2024-01-01T04:00:00Z"},
		{"2024-01-01T00:00:00-05:00", "2024-01-01T05:00:00Z"},
		{"2024-06-30T23:59:59.999999999+14:00", "2024-06-30T09:59:59.999999999Z"},
	}
	for _, pair := range pairs {
		left, err := ParseDateTimeZoneText(pair[0])
		if err != nil { t.Fatal(err) }
		right, err := ParseDateTimeZoneText(pair[1])
		if err != nil { t.Fatal(err) }
		leftValue := temporalValueForArithmeticTest(t, left)
		rightValue := temporalValueForArithmeticTest(t, right)
		equal, err := valuesEqualWithContext(leftValue, rightValue, NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		comparison, err := compareTemporalValues(leftValue, rightValue)
		if err != nil { t.Fatal(err) }
		if !equal || comparison != 0 {
			t.Errorf("%s and %s: equality=%t comparison=%d; want equal and comparison zero", pair[0], pair[1], equal, comparison)
		}
	}
}

func TestDateTimeAndDateTimeZoneRemainDifferentEqualityDomains(t *testing.T) {
	wallClock, err := NewDateTime(time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC))
	if err != nil { t.Fatal(err) }
	zoned, err := ParseDateTimeZoneText("2024-01-01T12:00:00Z")
	if err != nil { t.Fatal(err) }
	left := temporalValueForArithmeticTest(t, wallClock)
	right := temporalValueForArithmeticTest(t, zoned)
	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if equal { t.Fatal("DateTime and DateTimeZone must not compare equal across temporal domains") }
	if _, err := compareTemporalValues(left, right); err == nil {
		t.Fatal("DateTime and DateTimeZone must not be ordered across temporal domains")
	}
}


// P10-2148: structural equality, relational comparison, and collection
// ordering must share exactly one temporal identity relation.
func TestTemporalEqualityAndOrderingShareCanonicalComparison(t *testing.T) {
	cases := []struct {
		name string
		left, right Temporal
		want int
	}{
		{
			name: "date identity",
			left: mustTemporal(t)(NewDate(2024, time.February, 29)),
			right: mustTemporal(t)(NewDate(2024, time.February, 29)),
			want: 0,
		},
		{
			name: "time nanosecond ordering",
			left: mustTemporal(t)(NewTime(12, 0, 0, 1)),
			right: mustTemporal(t)(NewTime(12, 0, 0, 2)),
			want: -1,
		},
		{
			name: "datetime uses wall clock rather than source location",
			left: mustTemporal(t)(NewDateTime(time.Date(2024, 3, 1, 12, 0, 0, 123, time.FixedZone("west", -5*3600)))),
			right: mustTemporal(t)(NewDateTime(time.Date(2024, 3, 1, 12, 0, 0, 123, time.FixedZone("east", 8*3600)))),
			want: 0,
		},
		{
			name: "datetimezone same instant across offsets",
			left: mustTemporal(t)(ParseDateTimeZoneText("2024-01-01T12:00:00.000000123+08:00")),
			right: mustTemporal(t)(ParseDateTimeZoneText("2024-01-01T04:00:00.000000123Z")),
			want: 0,
		},
		{
			name: "datetimezone one nanosecond difference",
			left: mustTemporal(t)(ParseDateTimeZoneText("2024-01-01T12:00:00.000000123+08:00")),
			right: mustTemporal(t)(ParseDateTimeZoneText("2024-01-01T04:00:00.000000124Z")),
			want: -1,
		},
		{
			name: "datetimezone opposite offset ordering",
			left: mustTemporal(t)(ParseDateTimeZoneText("2024-01-01T00:00:00-14:00")),
			right: mustTemporal(t)(ParseDateTimeZoneText("2024-01-01T00:00:00+14:00")),
			want: 1,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			left := temporalValueForArithmeticTest(t, test.left)
			right := temporalValueForArithmeticTest(t, test.right)
			canonical, err := compareTemporalScalars(test.left, test.right)
			if err != nil { t.Fatal(err) }
			relational, err := compareTemporalValues(left, right)
			if err != nil { t.Fatal(err) }
			sortable, err := compareSortableValues(left, right)
			if err != nil { t.Fatal(err) }
			equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
			if err != nil { t.Fatal(err) }
			if canonical != test.want || relational != test.want || sortable != test.want {
				t.Fatalf("canonical/relational/sortable = %d/%d/%d, want %d", canonical, relational, sortable, test.want)
			}
			if equal != (test.want == 0) {
				t.Fatalf("structural equality = %t, comparison = %d", equal, test.want)
			}
		})
	}
}

func TestCanonicalTemporalComparisonRejectsCrossDomainValues(t *testing.T) {
	date := mustTemporal(t)(NewDate(2024, time.January, 1))
	dateTime := mustTemporal(t)(NewDateTime(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)))
	dateTimeZone := mustTemporal(t)(ParseDateTimeZoneText("2024-01-01T00:00:00Z"))
	for _, pair := range [][2]Temporal{{date, dateTime}, {dateTime, dateTimeZone}, {date, dateTimeZone}} {
		if _, err := compareTemporalScalars(pair[0], pair[1]); !errors.Is(err, ErrTypeMismatch) {
			t.Errorf("cross-domain comparison error = %v, want ErrTypeMismatch", err)
		}
	}
	if _, err := compareTemporalScalars(Temporal{}, Temporal{}); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("invalid temporal comparison error = %v, want ErrTypeMismatch", err)
	}
}


func TestTemporalArithmeticRejectsInvalidDurationAndNumberPayloads(t *testing.T) {
	validDuration, err := DurationFromSeconds(big.NewRat(2, 1))
	if err != nil {
		t.Fatal(err)
	}
	validDurationValue, err := DurationValue(validDuration)
	if err != nil {
		t.Fatal(err)
	}
	validNumber := NumberFromInt64(2)
	invalidDuration := Value{kind: KindDuration}
	invalidNumber := Value{kind: KindNumber}

	cases := []struct {
		name string
		operator token.Kind
		left, right Value
	}{
		{name: "add invalid left duration", operator: token.Plus, left: invalidDuration, right: validDurationValue},
		{name: "subtract invalid right duration", operator: token.Minus, left: validDurationValue, right: invalidDuration},
		{name: "multiply invalid duration", operator: token.Star, left: invalidDuration, right: validNumber},
		{name: "multiply by invalid number", operator: token.Star, left: validDurationValue, right: invalidNumber},
		{name: "divide by invalid number", operator: token.Slash, left: validDurationValue, right: invalidNumber},
		{name: "divide by invalid duration", operator: token.Slash, left: validDurationValue, right: invalidDuration},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := evaluateTemporalArithmetic(test.operator, test.left, test.right); !errors.Is(err, ErrTypeMismatch) {
				t.Fatalf("evaluateTemporalArithmetic error = %v, want ErrTypeMismatch", err)
			}
		})
	}
}


// P10-2150: keep Duration operator behavior covered through parsed M source,
// not only through the evaluator's internal Value entry point.
func TestDurationArithmeticFromMSource(t *testing.T) {
	tests := []struct {
		name string
		source string
		want string
	}{
		{
			name: "addition",
			source: `Duration.FromText("0.00:00:01.5") + Duration.FromText("0.00:00:00.5")`,
			want: "0.00:00:02",
		},
		{
			name: "subtraction",
			source: `Duration.FromText("0.00:00:01.5") - Duration.FromText("0.00:00:00.5")`,
			want: "0.00:00:01",
		},
		{
			name: "duration multiplied by number",
			source: `Duration.FromText("0.00:00:01.5") * 2`,
			want: "0.00:00:03",
		},
		{
			name: "number multiplied by duration",
			source: `2 * Duration.FromText("0.00:00:01.5")`,
			want: "0.00:00:03",
		},
		{
			name: "duration divided by number",
			source: `Duration.FromText("0.00:00:01.5") / 2`,
			want: "0.00:00:00.75",
		},
		{
			name: "duration divided by duration",
			source: `Duration.FromText("0.00:00:01.5") / Duration.FromText("0.00:00:00.5")`,
			want: "3",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}
