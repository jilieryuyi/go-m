package runtime

import (
	"testing"
	"time"
)

func temporalNumber(t *testing.T, value Value, want string) {
	t.Helper()
	n,ok:=value.Number()
	if value.Kind()==KindError||!ok||n.RatString()!=want { t.Fatalf("got %s, want %s",value,want) }
}

func temporalValueString(t *testing.T, value Value, want string) {
	t.Helper()
	got,ok:=value.Temporal()
	if value.Kind()==KindError||!ok||got.String()!=want { t.Fatalf("got %s, want %s",value,want) }
}

func TestTimeComponents(t *testing.T) {
	value,err:=NewTime(12,34,56,250000000);if err!=nil{t.Fatal(err)}
	input,_:=TemporalValue(value)
	temporalNumber(t,callTemporalModuleFunction(t,"Time","Hour",input),"12")
	temporalNumber(t,callTemporalModuleFunction(t,"Time","Minute",input),"34")
	temporalNumber(t,callTemporalModuleFunction(t,"Time","Second",input),"225/4")
}

func TestDateTimeDateAndTimeExtraction(t *testing.T) {
	base:=time.Date(2024,2,29,12,34,56,123456789,time.UTC)
	dt,err:=NewDateTime(base);if err!=nil{t.Fatal(err)}
	input,_:=TemporalValue(dt)
	temporalValueString(t,callTemporalModuleFunction(t,"DateTime","Date",input),"2024-02-29")
	temporalValueString(t,callTemporalModuleFunction(t,"DateTime","Time",input),"12:34:56.123456789")
}

func TestDateTimeZoneComponentsAndConversions(t *testing.T) {
	base:=time.Date(2024,2,29,12,34,56,0,time.FixedZone("",-5*3600-30*60))
	dtz,err:=NewDateTimeZone(base);if err!=nil{t.Fatal(err)}
	input,_:=TemporalValue(dtz)
	temporalValueString(t,callTemporalModuleFunction(t,"DateTimeZone","Date",input),"2024-02-29")
	temporalValueString(t,callTemporalModuleFunction(t,"DateTimeZone","Time",input),"12:34:56")
	temporalNumber(t,callTemporalModuleFunction(t,"DateTimeZone","ZoneHours",input),"-5")
	temporalNumber(t,callTemporalModuleFunction(t,"DateTimeZone","ZoneMinutes",input),"-30")
	utc:=callTemporalModuleFunction(t,"DateTimeZone","ToUtc",input)
	temporalValueString(t,utc,"2024-02-29T18:04:56Z")
	local:=callTemporalModuleFunction(t,"DateTimeZone","ToLocal",utc)
	localTemporal,ok:=local.Temporal()
	if local.Kind()==KindError||!ok { t.Fatalf("ToLocal failed: %s",local) }
	localTime,_:=localTemporal.Time()
	_,offset:=localTime.Zone()
	// DateTimeZone.ToLocal uses the deterministic UTC conversion context by
	// default; explicit injection is covered by
	// TestTemporalIntrinsicsUseEvaluationConversionContext.
	if offset!=0 || !localTime.Equal(base) { t.Fatalf("ToLocal result = %s offset %d, want instant-preserving UTC local offset",localTime,offset) }
}
