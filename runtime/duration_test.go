package runtime

import (
	"encoding/json"
	"math/big"
	"testing"

	"github.com/jilieryuyi/go-m/token"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestDurationParsingFormattingAndExactValue(t *testing.T) {
	value, err := ParseDurationText("-2.03:04:05.125")
	if err != nil { t.Fatal(err) }
	if got := value.String(); got != "-2.03:04:05.125" { t.Fatalf("String() = %q", got) }
	seconds, _ := value.Seconds()
	want := new(big.Rat).SetFrac(big.NewInt(-183845125), big.NewInt(1000))
	if seconds.Cmp(want) != 0 { t.Fatalf("seconds = %s, want %s", seconds, want) }
	if _, err := ParseDurationText("0.00:00:60"); err == nil { t.Fatal("expected invalid seconds component") }
	if _, err := ParseDurationText("0.00:00:01.5"); err != nil { t.Fatalf("fractional seconds rejected: %v", err) }
}

func TestDurationValueCodecPreservesExactRational(t *testing.T) {
	duration, _ := DurationFromSeconds(big.NewRat(1,3))
	value, err := DurationValue(duration); if err != nil { t.Fatal(err) }
	codec := NewValueCodec()
	envelope, err := codec.Encode(value,nil); if err != nil { t.Fatal(err) }
	wire, err := json.Marshal(envelope); if err != nil { t.Fatal(err) }
	var decodedEnvelope HostValue
	if err := json.Unmarshal(wire,&decodedEnvelope); err != nil { t.Fatal(err) }
	decoded, err := codec.Decode(decodedEnvelope); if err != nil { t.Fatal(err) }
	got, ok := decoded.Duration(); if !ok { t.Fatal("decoded value is not Duration") }
	gotSeconds,_:=got.Seconds()
	if gotSeconds.Cmp(big.NewRat(1,3))!=0 { t.Fatalf("round trip changed exact seconds: %s",gotSeconds) }
}

func TestDurationAndTemporalArithmetic(t *testing.T) {
	oneDay, _ := DurationFromSeconds(big.NewRat(86400,1))
	durationValue, _ := DurationValue(oneDay)
	date, _ := NewDate(2024,2,28)
	dateValue, _ := TemporalValue(date)
	shifted, err := evaluateArithmetic(token.Plus,dateValue,durationValue)
	if err != nil { t.Fatal(err) }
	shiftedTemporal,_:=shifted.Temporal()
	if shiftedTemporal.String()!="2024-02-29" { t.Fatalf("date + one day = %s",shiftedTemporal) }

	start, _ := NewDateTimeTextForTest("2024-01-01T00:00:00")
	end, _ := NewDateTimeTextForTest("2024-01-02T12:00:00")
	startValue,_:=TemporalValue(start); endValue,_:=TemporalValue(end)
	difference,err:=evaluateArithmetic(token.Minus,endValue,startValue);if err!=nil{t.Fatal(err)}
	d,ok:=difference.Duration();if !ok{t.Fatal("datetime subtraction did not return duration")}
	total,_:=d.Seconds();if total.Cmp(big.NewRat(129600,1))!=0{t.Fatalf("difference = %s seconds",total)}
	twice,err:=evaluateArithmetic(token.Star,difference,NumberFromInt64(2));if err!=nil{t.Fatal(err)}
	doubled,_:=twice.Duration();seconds,_:=doubled.Seconds();if seconds.Cmp(big.NewRat(259200,1))!=0{t.Fatalf("scaled duration = %s",seconds)}
}

func NewDateTimeTextForTest(text string) (Temporal,error) { return ParseDateTimeText(text,"invariant") }

func TestDurationStandardLibraryAndTemporalFormatting(t *testing.T) {
	library,err:=NewStandardLibrary();if err!=nil{t.Fatal(err)}
	call:=func(moduleName,functionName string,args ...Value)Value{
		module,ok:=library[moduleName];if !ok{t.Fatalf("missing module %s",moduleName)}
		fn,ok:=module.Field(functionName);if !ok{t.Fatalf("missing %s.%s",moduleName,functionName)}
		callable,ok:=fn.Function();if !ok{t.Fatalf("%s.%s is not callable",moduleName,functionName)}
		return callable.Call(args)
	}
	parsed:=call("Duration","FromText",TextValue("1.02:03:04.5"))
	if parsed.Kind()!=KindDuration{t.Fatalf("Duration.FromText = %s",parsed)}
	formatted:=call("Duration","ToText",parsed)
	if text,_:=formatted.Text();text!="1.02:03:04.5"{t.Fatalf("Duration.ToText = %s",formatted)}
	date,_:=NewDate(2024,2,29);dateValue,_:=TemporalValue(date)
	formatted=call("Date","ToText",dateValue,TextValue("yyyy/MM/dd"))
	if text,_:=formatted.Text();text!="2024/02/29"{t.Fatalf("Date.ToText = %s",formatted)}
	added:=call("Date","AddMonths",dateValue,NumberFromInt64(1))
	if added.Kind()!=KindTemporal{t.Fatalf("Date.AddMonths = %s",added)}
	addedDate,_:=added.Temporal()
	if addedDate.String()!="2024-03-29"{t.Fatalf("Date.AddMonths = %s",addedDate)}
}

func TestDateTimeDifferenceBeyondTimeDurationRange(t *testing.T) {
	start,err:=ParseDateTimeText("1000-01-01T00:00:00","invariant");if err!=nil{t.Fatal(err)}
	end,err:=ParseDateTimeText("9000-01-01T00:00:00","invariant");if err!=nil{t.Fatal(err)}
	startValue,_:=TemporalValue(start);endValue,_:=TemporalValue(end)
	difference,err:=evaluateArithmetic(token.Minus,endValue,startValue);if err!=nil{t.Fatal(err)}
	duration,ok:=difference.Duration();if !ok{t.Fatal("expected duration")}
	seconds,_:=duration.Seconds()
	if seconds.Cmp(big.NewRat(9_000_000_000,1))<=0{t.Fatalf("large date difference unexpectedly small: %s",seconds)}
}

func TestTemporalFormatCultureValidationAndDateTimeMinutes(t *testing.T) {
	datetime,err:=ParseDateTimeText("2024-03-01T12:34:56","invariant");if err!=nil{t.Fatal(err)}
	formatted,err:=formatTemporal(datetime,"yyyy-MM-dd HH:mm:ss","invariant")
	if err!=nil||formatted!="2024-03-01 12:34:56"{t.Fatalf("formatted=%q err=%v",formatted,err)}
	if _,err:=formatTemporal(datetime,"","unsupported-CULTURE");err==nil{t.Fatal("expected unsupported culture error")}
}

func TestDurationComponentsAndCalendarClamping(t *testing.T) {
	library,err:=NewStandardLibrary();if err!=nil{t.Fatal(err)}
	module,_:=library["Duration"]
	duration,_:=ParseDurationText("-2.03:04:05.125")
	value,_:=DurationValue(duration)
	for _,test:=range []struct{name,want string}{{"Days","-2"},{"Hours","-3"},{"Minutes","-4"},{"Seconds","-41/8"}}{
		fn,ok:=module.Field(test.name);if !ok{t.Fatalf("missing Duration.%s",test.name)}
		callable,_:=fn.Function();result:=callable.Call([]Value{value})
		number,ok:=result.Number();if !ok||number.RatString()!=test.want{t.Errorf("Duration.%s = %v, want %s",test.name,result,test.want)}
	}
	date,_:=NewDate(2024,1,31);dateValue,_:=TemporalValue(date)
	dateModule,_:=library["Date"];fn,_:=dateModule.Field("AddMonths");callable,_:=fn.Function()
	result:=callable.Call([]Value{dateValue,NumberFromInt64(1)})
	got,ok:=result.Temporal();if !ok||got.String()!="2024-02-29"{t.Fatalf("Jan 31 + one month = %s",result)}
}

func TestDateTimeZoneAddSwitchAndRemoveZone(t *testing.T) {
	library,err:=NewStandardLibrary();if err!=nil{t.Fatal(err)}
	dt,_:=ParseDateTimeText("2024-03-01T12:30:00","invariant");dtValue,_:=TemporalValue(dt)
	dtModule,_:=library["DateTime"];add,_:=dtModule.Field("AddZone");addFn,_:=add.Function()
	zoned:=addFn.Call([]Value{dtValue,NumberFromInt64(8)})
	zt,ok:=zoned.Temporal();if !ok||zt.String()!="2024-03-01T12:30:00+08:00"{t.Fatalf("AddZone = %s",zoned)}
	zoneModule,_:=library["DateTimeZone"];switchValue,_:=zoneModule.Field("SwitchZone");switchFn,_:=switchValue.Function()
	switched:=switchFn.Call([]Value{zoned,NumberFromInt64(0)})
	st,ok:=switched.Temporal();if !ok||st.String()!="2024-03-01T04:30:00Z"{t.Fatalf("SwitchZone = %s",switched)}
	remove,_:=zoneModule.Field("RemoveZone");removeFn,_:=remove.Function()
	plain:=removeFn.Call([]Value{zoned});pt,ok:=plain.Temporal()
	if !ok||pt.String()!="2024-03-01T12:30:00"{t.Fatalf("RemoveZone = %s",plain)}
}

func TestTableTransformColumnTypesDuration(t *testing.T) {
	table,err:=NewTable([]TableColumn{{Name:"span"}},[]Value{mustRecord(t,RecordField{Name:"span",Value:TextValue("1.02:03:04.5")})})
	if err!=nil{t.Fatal(err)}
	typed,err:=table.TransformColumnTypesLazy([]TableColumnTypeTransform{{Column:"span",Type:semantic.Type{Kind:semantic.TypePrimitive,Name:"duration"}}})
	if err!=nil{t.Fatal(err)}
	result,err:=typed.Materialize(NewEvaluationContext(),0);if err!=nil{t.Fatal(err)}
	value,found,err:=result.rows[0].FieldWithContext("span",NewEvaluationContext())
	if err!=nil||!found{t.Fatalf("span field found=%v err=%v",found,err)}
	duration,ok:=value.Duration();if !ok||duration.String()!="1.02:03:04.5"{t.Fatalf("converted duration = %s",value)}
}

func TestDurationDefaultOrderingAndTypeInference(t *testing.T) {
	a,_:=DurationFromSeconds(big.NewRat(1,2));b,_:=DurationFromSeconds(big.NewRat(1,1))
	av,_:=DurationValue(a);bv,_:=DurationValue(b)
	if comparison,err:=av.Compare(bv);err!=nil||comparison>=0{t.Fatalf("duration comparison=%d err=%v",comparison,err)}
	inferred,err:=inferRuntimeValueType(av,NewEvaluationContext(),0)
	if err!=nil||inferred.Name!="duration"{t.Fatalf("inferred type=%s err=%v",inferred,err)}
	matches,err:=valueMatchesType(av,semantic.Type{Kind: semantic.TypePrimitive, Name: "duration"},NewEvaluationContext())
	if err!=nil||!matches{t.Fatalf("duration type match=%v err=%v",matches,err)}
}

func TestDurationTextRejectsNonDecimalRationals(t *testing.T) {
	for _, input := range []string{
		"0.00:00:1/3",
		"0.00:00:1e2",
		"0.00:00:1.2.3",
		"0.00:00:.5",
		"0.00:00:1.",
		"0.24:00:00",
		"0.00:60:00",
		"0.00:00:60",
	} {
		if _, err := ParseDurationText(input); err == nil {
			t.Errorf("ParseDurationText(%q) unexpectedly succeeded", input)
		}
	}
	if _, err := ParseDurationText("+1.02:03:04.5"); err != nil {
		t.Fatalf("positive sign should be accepted: %v", err)
	}
}

func TestDurationStringFormatsRepeatingRationalWithoutLosingStoredExactness(t *testing.T) {
	value, err := DurationFromSeconds(big.NewRat(1, 3))
	if err != nil { t.Fatal(err) }
	if got, want := value.String(), "0.00:00:00.333333333333333333"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	seconds, _ := value.Seconds()
	if seconds.Cmp(big.NewRat(1, 3)) != 0 {
		t.Fatalf("formatting mutated exact duration: %s", seconds)
	}
}
