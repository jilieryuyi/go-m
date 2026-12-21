package runtime

import (
	"fmt"
	"math/big"
	"strings"
	"time"
)

// Placeholder markers must survive time.Format unchanged. Go's layout engine
// reacts to digits and to a few letter sequences ("Jan", "Mon", "PM", "-07"),
// so markers are made of control bytes, which Format copies verbatim.
const (
	temporalMarkerStart byte = 0x01
	temporalMarkerEnd   byte = 0x02
)

func temporalMarker(code byte) string {
	return string([]byte{temporalMarkerStart, code, temporalMarkerEnd})
}

// temporalLiteralMarker encodes the literal index with a run of 0x21 bytes so
// that no marker is a prefix of another, keeping the restoration order-free.
func temporalLiteralMarker(index int) string {
	return string(temporalMarkerStart) + strings.Repeat("\x21", index+1) + string(temporalMarkerEnd)
}

// temporalFractionMarkerAt is the index-encoded placeholder for a fractional
// second directive. Its payload byte differs from the literal payload so the
// two families never overlap.
func temporalFractionMarkerAt(index int) string {
	return string(temporalMarkerStart) + strings.Repeat("\x1a", index+1) + string(temporalMarkerEnd)
}

// temporalFraction describes a "F"/"FFFFFFF" (optional digits) or "f"/"fffffff"
// (fixed digits) fractional second directive. Go's own 9/0 directives cannot
// express it: Go always drops every digit of a zero "999" fraction and keeps
// the separator of a "000" one, while these directives drop trailing zeros and
// remove an unquoted separator only when nothing remains.
type temporalFraction struct {
	digits    int    // number of fractional digits requested
	optional  bool   // F drops trailing zeros, f keeps them
	separator string // separator emitted in front of non-empty digits
}

func (f temporalFraction) render(t time.Time) string {
	digits := fmt.Sprintf("%09d", t.Nanosecond())
	if f.digits <= len(digits) {
		digits = digits[:f.digits]
	} else {
		digits += strings.Repeat("0", f.digits-len(digits))
	}
	if f.optional {
		digits = strings.TrimRight(digits, "0")
	}
	if digits == "" {
		return ""
	}
	return f.separator + digits
}

var (
	temporalMarkerYear       = temporalMarker(0x10)
	temporalMarkerHour24     = temporalMarker(0x11)
	temporalMarkerHour12     = temporalMarker(0x12)
	temporalMarkerZoneKind   = temporalMarker(0x13)
	temporalMarkerAMPM       = temporalMarker(0x14)
	temporalMarkerDesignator = temporalMarker(0x15)
	temporalMarkerMonthFull  = temporalMarker(0x16)
	temporalMarkerMonthShort = temporalMarker(0x17)
	temporalMarkerDayFull    = temporalMarker(0x18)
	temporalMarkerDayShort   = temporalMarker(0x19)
)

func temporalFormatLayout(format string, kind TemporalKind) (string, []string, []temporalFraction) {
	// A doubled backslash is the escaped representation of the escape character
	// itself, so it collapses to one before the single-character escapes are
	// consumed; otherwise "\\M" would emit a stray backslash and re-tokenize the M.
	format = strings.ReplaceAll(format, `\\`, `\`)
	var b strings.Builder
	literals := make([]string, 0)
	fractions := make([]temporalFraction, 0)
	pendingSeparator := ""
	literal := func(value string) {
		b.WriteString(temporalLiteralMarker(len(literals)))
		literals = append(literals, value)
		pendingSeparator = ""
	}
	tokens := []struct{ token, layout string }{
		{"yyyy", "2006"}, {"yyy", "2006"}, {"yy", "06"}, {"y", temporalMarkerYear},
		{"MMMM", temporalMarkerMonthFull}, {"MMM", temporalMarkerMonthShort}, {"MM", "01"}, {"M", "1"},
		{"dddd", temporalMarkerDayFull}, {"ddd", temporalMarkerDayShort}, {"dd", "02"}, {"d", "2"},
		{"HH", "15"}, {"H", temporalMarkerHour24}, {"hh", "03"}, {"h", temporalMarkerHour12},
		{"mm", "04"}, {"m", "4"}, {"ss", "05"}, {"s", "5"}, {"tt", temporalMarkerAMPM}, {"t", temporalMarkerDesignator},
		{"zzz", "-07:00"}, {"zz", "-07"}, {"z", "-7"}, {"K", temporalMarkerZoneKind},
	}
	fractionToken := func(rest string) (int, bool, bool) {
		for size := 7; size >= 1; size-- {
			if len(rest) < size {
				continue
			}
			run := true
			for k := 0; k < size; k++ {
				if rest[k] != 'F' && rest[k] != 'f' { run = false; break }
			}
			if run { return size, rest[0] == 'F', true }
		}
		return 0, false, false
	}
	for i := 0; i < len(format); {
		if format[i] == '\\' {
			i++
			if i < len(format) { literal(format[i:i+1]); i++ } else { literal("\\") }
			continue
		}
		if format[i] == '\'' || format[i] == '"' {
			quote := format[i]
			i++
			var quoted strings.Builder
			for i < len(format) {
				if format[i] == quote {
					if i+1 < len(format) && format[i+1] == quote { quoted.WriteByte(quote); i += 2; continue }
					i++
					break
				}
				quoted.WriteByte(format[i]); i++
			}
			literal(quoted.String())
			continue
		}
		if size, optional, ok := fractionToken(format[i:]); ok {
			b.WriteString(temporalFractionMarkerAt(len(fractions)))
			fractions = append(fractions, temporalFraction{digits: size, optional: optional, separator: pendingSeparator})
			pendingSeparator = ""
			i += size
			continue
		}
		if format[i] == '.' && i+1 < len(format) && (format[i+1] == 'F' || format[i+1] == 'f') {
			pendingSeparator = "."
			i++
			continue
		}
		pendingSeparator = ""
		matched := false
		for _, item := range tokens {
			if strings.HasPrefix(format[i:], item.token) {
				layout := item.layout
				if (item.token == "M" || item.token == "MM" || item.token == "MMM" || item.token == "MMMM") && kind == TemporalTime { layout = item.token }
				if strings.HasPrefix(item.token, "z") && kind != TemporalDateTimeZone { layout = item.token }
				if item.token == "K" && kind != TemporalDateTimeZone { layout = "" }
				b.WriteString(layout); i += len(item.token); matched = true; break
			}
		}
		if !matched { literal(format[i:i+1]); i++ }
	}
	return b.String(), literals, fractions
}

func temporalFormatNameTokens(t time.Time, culture string) (string, string, string, string) {
	month := int(t.Month()) - 1
	day := int(t.Weekday())
	monthsEN := []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	monthsDE := []string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
	monthsFR := []string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}
	monthsShortEN := []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	monthsShortDE := []string{"Jan", "Feb", "Mär", "Apr", "Mai", "Jun", "Jul", "Aug", "Sep", "Okt", "Nov", "Dez"}
	monthsShortFR := []string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."}
	weekEN := []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	weekDE := []string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}
	weekFR := []string{"dimanche", "lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi"}
	weekShortEN := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	weekShortDE := []string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}
	weekShortFR := []string{"dim.", "lun.", "mar.", "mer.", "jeu.", "ven.", "sam."}
	months, shortMonths, weeks, shortWeeks := monthsEN, monthsShortEN, weekEN, weekShortEN
	normalized := strings.ToLower(strings.ReplaceAll(culture, "_", "-"))
	if normalized == "de" || normalized == "de-de" { months, shortMonths, weeks, shortWeeks = monthsDE, monthsShortDE, weekDE, weekShortDE }
	if normalized == "fr" || normalized == "fr-fr" { months, shortMonths, weeks, shortWeeks = monthsFR, monthsShortFR, weekFR, weekShortFR }
	return months[month], shortMonths[month], weeks[day], shortWeeks[day]
}

func temporalStandardFormat(t time.Time, kind TemporalKind, specifier, culture string) (string, bool) {
	normalized := strings.ToLower(strings.ReplaceAll(culture, "_", "-"))
	if normalized == "" { normalized = "invariant" }
	shortDate := t.Format("2006-01-02")
	longDate := t.Format("Monday, January 2, 2006")
	shortTime := t.Format("15:04")
	longTime := t.Format("15:04:05")
	monthDay := t.Format("January 2")
	monthYear := t.Format("January 2006")
	switch normalized {
	case "en", "en-us", "invariant", "iv":
		shortDate = t.Format("1/2/2006")
		shortTime = t.Format("3:04 PM")
		longTime = t.Format("3:04:05 PM")
	case "de", "de-de":
		shortDate = t.Format("02.01.2006")
		// Build localized long forms explicitly; time.Format does not localize names.
		_, _, weekday, _ := temporalFormatNameTokens(t, culture)
		month, _, _, _ := temporalFormatNameTokens(t, culture)
		longDate = fmt.Sprintf("%s, %d. %s %d", weekday, t.Day(), month, t.Year())
		monthDay = fmt.Sprintf("%d. %s", t.Day(), month)
		monthYear = fmt.Sprintf("%s %d", month, t.Year())
	case "fr", "fr-fr":
		shortDate = t.Format("02/01/2006")
		month, _, weekday, _ := temporalFormatNameTokens(t, culture)
		longDate = fmt.Sprintf("%s %d %s %d", weekday, t.Day(), month, t.Year())
		monthDay = fmt.Sprintf("%d %s", t.Day(), month)
		monthYear = fmt.Sprintf("%s %d", month, t.Year())
	default:
		return "", false
	}
	switch specifier {
	case "d":
		if kind == TemporalTime { return "", false }; return shortDate, true
	case "D":
		if kind == TemporalTime { return "", false }; return longDate, true
	case "t":
		if kind == TemporalDate { return "", false }; return shortTime, true
	case "T":
		if kind == TemporalDate { return "", false }; return longTime, true
	case "g":
		if kind != TemporalDateTime && kind != TemporalDateTimeZone { return "", false }
		return shortDate + " " + shortTime, true
	case "G":
		if kind != TemporalDateTime && kind != TemporalDateTimeZone { return "", false }
		return shortDate + " " + longTime, true
	case "M", "m":
		if kind == TemporalTime { return "", false }; return monthDay, true
	case "Y", "y":
		if kind == TemporalTime { return "", false }; return monthYear, true
	}
	return "", false
}

func formatTemporal(value Temporal, format, culture string) (string, error) {
	if !value.IsValid() { return "", ErrTypeMismatch }
	if culture != "" { if _, err := temporalDateLayouts(culture); err != nil { return "", err } }
	t, _ := value.Time()
	if len(format) == 1 {
		if standard, ok := temporalStandardFormat(t, value.Kind(), format, culture); ok {
			return standard, nil
		}
		// A recognised standard specifier that cannot represent this kind is
		// rejected instead of silently falling through to custom token parsing,
		// which would append fields the value does not carry.
		if strings.ContainsAny(format, "dDtTgGMmyY") {
			return "", fmt.Errorf("%w: standard format %q is not valid for this temporal kind", ErrTypeMismatch, format)
		}
		switch format {
		case "O", "o":
			switch value.Kind() {
			case TemporalDate: return t.Format("2006-01-02"), nil
			case TemporalTime: return t.Format("15:04:05.0000000"), nil
			case TemporalDateTime: return t.Format("2006-01-02T15:04:05.0000000"), nil
			case TemporalDateTimeZone: return t.Format("2006-01-02T15:04:05.0000000-07:00"), nil
			}
		case "s":
			if value.Kind() == TemporalDate { return t.Format("2006-01-02"), nil }
			return t.Format("2006-01-02T15:04:05"), nil
		case "u":
			if value.Kind() == TemporalDate { return t.Format("2006-01-02"), nil }
			return t.UTC().Format("2006-01-02 15:04:05Z"), nil
		case "R", "r":
			return t.UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT"), nil
		}
	}
	if format == "" {
		switch value.Kind() {
		case TemporalDate:
			switch strings.ToLower(strings.ReplaceAll(culture, "_", "-")) {
			case "de", "de-de": return t.Format("02.01.2006"), nil
			case "fr", "fr-fr": return t.Format("02/01/2006"), nil
			case "en", "en-us": return t.Format("1/2/2006"), nil
			}
		case TemporalDateTime:
			switch strings.ToLower(strings.ReplaceAll(culture, "_", "-")) {
			case "de", "de-de": return t.Format("02.01.2006 15:04:05"), nil
			case "fr", "fr-fr": return t.Format("02/01/2006 15:04:05"), nil
			case "en", "en-us": return t.Format("1/2/2006 3:04:05 PM"), nil
			}
		}
		return value.String(), nil
	}
	layout, literals, fractions := temporalFormatLayout(format, value.Kind())
	formatted := t.Format(layout)
	// Go drops the decimal point of a ".999"-style directive when every
	// fractional digit is zero, and Power Query keeps the digits of an explicit
	// fraction while only dropping an unquoted separator. Fractions are therefore
	// rendered separately and substituted back after the layout is formatted.
	for i, fraction := range fractions {
		formatted = strings.ReplaceAll(formatted, temporalFractionMarkerAt(i), fraction.render(t))
	}
	formatted = strings.ReplaceAll(formatted, temporalMarkerHour24, fmt.Sprintf("%d", t.Hour()))
	hour12 := t.Hour() % 12
	if hour12 == 0 { hour12 = 12 }
	formatted = strings.ReplaceAll(formatted, temporalMarkerHour12, fmt.Sprintf("%d", hour12))
	formatted = strings.ReplaceAll(formatted, temporalMarkerYear, fmt.Sprintf("%d", t.Year()))
	zoneKind := ""
	if value.Kind() == TemporalDateTimeZone {
		_, offset := t.Zone()
		if offset == 0 { zoneKind = "Z" } else { zoneKind = t.Format("-07:00") }
	}
	formatted = strings.ReplaceAll(formatted, temporalMarkerZoneKind, zoneKind)
	am, pm := "AM", "PM"
	normalizedCulture := strings.ToLower(strings.ReplaceAll(culture, "_", "-"))
	switch normalizedCulture {
	case "de", "de-de":
		am, pm = "vorm.", "nachm."
	}
	designator := pm
	if t.Hour() < 12 { designator = am }
	formatted = strings.ReplaceAll(formatted, temporalMarkerAMPM, designator)
	formatted = strings.ReplaceAll(formatted, temporalMarkerDesignator, string([]rune(designator)[0]))
	monthFull, monthShort, dayFull, dayShort := temporalFormatNameTokens(t, culture)
	formatted = strings.ReplaceAll(formatted, temporalMarkerMonthFull, monthFull)
	formatted = strings.ReplaceAll(formatted, temporalMarkerMonthShort, monthShort)
	formatted = strings.ReplaceAll(formatted, temporalMarkerDayFull, dayFull)
	formatted = strings.ReplaceAll(formatted, temporalMarkerDayShort, dayShort)
	for i, literal := range literals {
		formatted = strings.ReplaceAll(formatted, temporalLiteralMarker(i), literal)
	}
	return formatted, nil
}

func durationFromValue(value Value) (Duration,error) {
	if d,ok:=value.Duration();ok{return d,nil}
	if n,ok:=value.Number();ok{return DurationFromSeconds(new(big.Rat).Mul(n,big.NewRat(86400,1)))}
	if text,ok:=value.Text();ok{return ParseDurationText(text)}
	return Duration{},fmt.Errorf("%w: cannot convert kind %d to duration",ErrTypeMismatch,value.Kind())
}

func durationComponent(value Duration, unit int64) *big.Rat {
	seconds,_:=value.Seconds()
	negative:=seconds.Sign()<0
	absolute:=new(big.Rat).Abs(seconds)
	whole:=new(big.Int).Quo(absolute.Num(),absolute.Denom())
	remainder:=new(big.Rat).Sub(absolute,new(big.Rat).SetInt(whole))
	var component *big.Int
	switch unit {
	case 86400:
		component=new(big.Int).Quo(whole,big.NewInt(86400))
	case 3600:
		component=new(big.Int).Mod(whole,big.NewInt(86400))
		component.Quo(component,big.NewInt(3600))
	case 60:
		component=new(big.Int).Mod(whole,big.NewInt(3600))
		component.Quo(component,big.NewInt(60))
	default:
		component=new(big.Int).Mod(whole,big.NewInt(60))
	}
	result:=new(big.Rat).SetInt(component)
	if unit==1 { result.Add(result,remainder) }
	if negative { result.Neg(result) }
	return result
}

func temporalStandardLibraryModules() map[string][]*NativeFunction {
	formatFn:=func(name string, kind TemporalKind) *NativeFunction {
		return stdlibFunctionWithOptional(name,[]string{"value","format","culture"},[]int{1,2},func(a []Value,_ *EvaluationContext)(Value,error){
			t,ok:=a[0].Temporal(); if !ok || t.Kind()!=kind{return Value{},fmt.Errorf("%s: expected temporal kind %d",name,kind)}
			format,culture:="",""
			if len(a)>1 && a[1].Kind()!=KindNull { format,ok=a[1].Text();if !ok{return Value{},fmt.Errorf("%s: format must be text or null",name)} }
			if len(a)>2 && a[2].Kind()!=KindNull { culture,ok=a[2].Text();if !ok{return Value{},fmt.Errorf("%s: culture must be text or null",name)} }
			text,err:=formatTemporal(t,format,culture);if err!=nil{return Value{},err};return TextValue(text),nil
		})
	}
	dateAdd:=func(name string, unit string)*NativeFunction{
		return stdlibFunction(name,[]string{"date","amount"},nil,func(a []Value,_ *EvaluationContext)(Value,error){
			value,ok:=a[0].Temporal()
			if !ok || (value.Kind()!=TemporalDate && value.Kind()!=TemporalDateTime && value.Kind()!=TemporalDateTimeZone) { return Value{},fmt.Errorf("%s: expected date, datetime, or datetimezone",name) }
			n,ok:=a[1].Number();if !ok||!n.IsInt()||!n.Num().IsInt64(){return Value{},fmt.Errorf("%s amount must be an int64 integer",name)}
			base,_:=value.Time(); amount64:=n.Num().Int64()
			if (unit=="months" && (amount64 < -120000 || amount64 > 120000)) || (unit=="years" && (amount64 < -9999 || amount64 > 9999)) || (unit=="days" && (amount64 < -3652058 || amount64 > 3652058)) { return Value{},fmt.Errorf("%s amount is outside supported date range",name) }
			switch unit {
			case "days":
				base=base.AddDate(0,0,int(amount64))
			case "months":
				target:=time.Date(base.Year(),base.Month()+time.Month(amount64),1,base.Hour(),base.Minute(),base.Second(),base.Nanosecond(),base.Location())
				last:=time.Date(target.Year(),target.Month()+1,0,base.Hour(),base.Minute(),base.Second(),base.Nanosecond(),base.Location()).Day()
				day:=base.Day();if day>last{day=last}
				base=time.Date(target.Year(),target.Month(),day,base.Hour(),base.Minute(),base.Second(),base.Nanosecond(),base.Location())
			case "years":
				year:=base.Year()+int(amount64);month:=base.Month();day:=base.Day()
				last:=time.Date(year,month+1,0,base.Hour(),base.Minute(),base.Second(),base.Nanosecond(),base.Location()).Day();if day>last{day=last}
				base=time.Date(year,month,day,base.Hour(),base.Minute(),base.Second(),base.Nanosecond(),base.Location())
			}
			switch value.Kind() {
			case TemporalDate:
				result,err:=NewDate(base.Year(),base.Month(),base.Day());if err!=nil{return Value{},err};return TemporalValue(result)
			case TemporalDateTime:
				result,err:=NewDateTime(base);if err!=nil{return Value{},err};return TemporalValue(result)
			default:
				result,err:=NewDateTimeZone(base);if err!=nil{return Value{},err};return TemporalValue(result)
			}
		})
	}
	addZone:=stdlibFunctionWithOptional("DateTime.AddZone",[]string{"datetime","hours","minutes"},[]int{2},func(a []Value,_ *EvaluationContext)(Value,error){
		t,ok:=a[0].Temporal();if !ok||t.Kind()!=TemporalDateTime{return Value{},ErrTypeMismatch}
		h,ok:=a[1].Number();if !ok||!h.IsInt()||!h.Num().IsInt64(){return Value{},fmt.Errorf("DateTime.AddZone hours must be integer")}
		minutes:=int64(0);if len(a)>2&&a[2].Kind()!=KindNull{m,mok:=a[2].Number();if !mok||!m.IsInt()||!m.Num().IsInt64(){return Value{},fmt.Errorf("DateTime.AddZone minutes must be integer")};minutes=m.Num().Int64()}
		hours:=h.Num().Int64();offset,offsetErr:=temporalZoneOffset(hours,minutes);if offsetErr!=nil{return Value{},fmt.Errorf("DateTime.AddZone: %w",offsetErr)}
		base,_:=t.Time();zoned:=time.Date(base.Year(),base.Month(),base.Day(),base.Hour(),base.Minute(),base.Second(),base.Nanosecond(),time.FixedZone("",int(offset)))
		result,err:=NewDateTimeZone(zoned);if err!=nil{return Value{},err};return TemporalValue(result)
	})
	removeZone:=stdlibFunction("DateTimeZone.RemoveZone",[]string{"datetimezone"},nil,func(a []Value,_ *EvaluationContext)(Value,error){
		t,ok:=a[0].Temporal();if !ok||t.Kind()!=TemporalDateTimeZone{return Value{},ErrTypeMismatch};base,_:=t.Time();result,err:=NewDateTime(base);if err!=nil{return Value{},err};return TemporalValue(result)
	})
	switchZone:=stdlibFunctionWithOptional("DateTimeZone.SwitchZone",[]string{"datetimezone","hours","minutes"},[]int{2},func(a []Value,_ *EvaluationContext)(Value,error){
		t,ok:=a[0].Temporal();if !ok||t.Kind()!=TemporalDateTimeZone{return Value{},ErrTypeMismatch}
		h,ok:=a[1].Number();if !ok||!h.IsInt()||!h.Num().IsInt64(){return Value{},fmt.Errorf("DateTimeZone.SwitchZone hours must be integer")}
		minutes:=int64(0);if len(a)>2&&a[2].Kind()!=KindNull{m,mok:=a[2].Number();if !mok||!m.IsInt()||!m.Num().IsInt64(){return Value{},fmt.Errorf("DateTimeZone.SwitchZone minutes must be integer")};minutes=m.Num().Int64()}
		hours:=h.Num().Int64();offset,offsetErr:=temporalZoneOffset(hours,minutes);if offsetErr!=nil{return Value{},fmt.Errorf("DateTimeZone.SwitchZone: %w",offsetErr)}
		base,_:=t.Time();shifted:=base.In(time.FixedZone("",int(offset)));result,err:=NewDateTimeZone(shifted);if err!=nil{return Value{},err};return TemporalValue(result)
	})
	durationFunctions:=[]*NativeFunction{
		stdlibFunction("Duration.FromText",[]string{"text"},nil,func(a []Value,_ *EvaluationContext)(Value,error){text,ok:=a[0].Text();if !ok{return Value{},ErrTypeMismatch};d,err:=ParseDurationText(text);if err!=nil{return Value{},err};return DurationValue(d)}),
		stdlibFunction("Duration.From",[]string{"value"},nil,func(a []Value,_ *EvaluationContext)(Value,error){if a[0].Kind()==KindNull{return NullValue(),nil};d,err:=durationFromValue(a[0]);if err!=nil{return Value{},err};return DurationValue(d)}),
		stdlibFunction("Duration.ToText",[]string{"duration"},nil,func(a []Value,_ *EvaluationContext)(Value,error){d,ok:=a[0].Duration();if !ok{return Value{},ErrTypeMismatch};return TextValue(d.String()),nil}),
	}
	for _,item:=range []struct{name string;unit int64}{{"Days",86400},{"Hours",3600},{"Minutes",60},{"Seconds",1}}{
		item:=item
		durationFunctions=append(durationFunctions,stdlibFunction("Duration."+item.name,[]string{"duration"},nil,func(a []Value,_ *EvaluationContext)(Value,error){d,ok:=a[0].Duration();if !ok{return Value{},ErrTypeMismatch};return NumberValue(durationComponent(d,item.unit)),nil}))
	}
	for _,item:=range []struct{name string;unit int64}{{"TotalDays",86400},{"TotalHours",3600},{"TotalMinutes",60},{"TotalSeconds",1}}{
		item:=item
		durationFunctions=append(durationFunctions,stdlibFunction("Duration."+item.name,[]string{"duration"},nil,func(a []Value,_ *EvaluationContext)(Value,error){d,ok:=a[0].Duration();if !ok{return Value{},ErrTypeMismatch};seconds,_:=d.Seconds();return NumberValue(new(big.Rat).Quo(seconds,big.NewRat(item.unit,1))),nil}))
	}
	timeAdd := stdlibFunction("Time.Add", []string{"time", "duration"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
		clock, ok := a[0].Temporal()
		if !ok || clock.Kind() != TemporalTime {
			return Value{}, fmt.Errorf("Time.Add: first argument must be time")
		}
		duration, ok := a[1].Duration()
		if !ok {
			return Value{}, fmt.Errorf("Time.Add: second argument must be duration")
		}
		result, err := temporalTimeAdd(clock, duration)
		if err != nil {
			return Value{}, fmt.Errorf("Time.Add: %w", err)
		}
		return TemporalValue(result)
	})
	temporalRecord := func(name string, kind TemporalKind, fields []string) *NativeFunction {
		return stdlibFunction(name, []string{"value"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			value, ok := a[0].Temporal()
			if !ok || value.Kind() != kind { return Value{}, fmt.Errorf("%s: unexpected temporal kind", name) }
			t, _ := value.Time()
			values := map[string]Value{
				"Year": NumberFromInt64(int64(t.Year())), "Month": NumberFromInt64(int64(t.Month())),
				"Day": NumberFromInt64(int64(t.Day())), "Hour": NumberFromInt64(int64(t.Hour())),
				"Minute": NumberFromInt64(int64(t.Minute())),
				"Second": NumberValue(new(big.Rat).SetFrac(big.NewInt(int64(t.Second())*1_000_000_000+int64(t.Nanosecond())), big.NewInt(1_000_000_000))),
			}
			if kind == TemporalDateTimeZone {
				_, offset := t.Zone()
				values["ZoneHours"] = NumberFromInt64(int64(offset / 3600))
				values["ZoneMinutes"] = NumberFromInt64(int64((offset % 3600) / 60))
			}
			recordFields := make([]RecordField, 0, len(fields))
			for _, field := range fields { recordFields = append(recordFields, RecordField{Name:field, Value:values[field]}) }
			return RecordValue(recordFields...)
		})
	}
	temporalFromRecord := func(name string, kind TemporalKind, fields []string) *NativeFunction {
		return &NativeFunction{Name:name, Parameters:[]NativeParameter{{Name:"record"}}, Contextual:func(a []Value, ctx *EvaluationContext)(Value,error){
			if a[0].Kind()!=KindRecord { return Value{}, fmt.Errorf("%s: expected record", name) }
			read := func(field string)(*big.Rat,error){
				value, found, err := a[0].FieldWithContext(field,ctx)
				if err!=nil{return nil,err}; if !found{return nil,fmt.Errorf("%s: missing field %q",name,field)}
				n,ok:=value.Number();if !ok{return nil,fmt.Errorf("%s: field %q must be numeric",name,field)}
				return n,nil
			}
			intField := func(field string)(int,error){
				n,err:=read(field);if err!=nil{return 0,err}
				if !n.IsInt()||!n.Num().IsInt64(){return 0,fmt.Errorf("%s: field %q must be an integer",name,field)}
				v:=n.Num().Int64();if int64(int(v))!=v{return 0,fmt.Errorf("%s: field %q is out of range",name,field)}
				return int(v),nil
			}
			parts:=map[string]int{}
			for _,field:=range fields { if field=="Second" {continue}; v,err:=intField(field);if err!=nil{return Value{},err};parts[field]=v }
			sec,err:=read("Second");if err!=nil{return Value{},err}
			nanos:=new(big.Rat).Mul(sec,big.NewRat(1_000_000_000,1))
			if !nanos.IsInt()||!nanos.Num().IsInt64(){return Value{},fmt.Errorf("%s: Second precision exceeds nanosecond resolution",name)}
			secondNanos:=nanos.Num().Int64()
			if secondNanos<0||secondNanos>=60_000_000_000{return Value{},fmt.Errorf("%s: Second must be in [0,60)",name)}
			second:=int(secondNanos/1_000_000_000); nano:=int(secondNanos%1_000_000_000)
			if kind != TemporalTime {
				if parts["Hour"] < 0 || parts["Hour"] > 23 || parts["Minute"] < 0 || parts["Minute"] > 59 { return Value{}, fmt.Errorf("%s: invalid hour or minute", name) }
			}
			var result Temporal
			switch kind {
			case TemporalTime:
				result,err=NewTime(parts["Hour"],parts["Minute"],second,nano)
			case TemporalDateTime:
				date, dateErr:=NewDate(parts["Year"],time.Month(parts["Month"]),parts["Day"]);if dateErr!=nil{return Value{},fmt.Errorf("%s: %w",name,dateErr)}
				base,_:=date.Time();base=time.Date(base.Year(),base.Month(),base.Day(),parts["Hour"],parts["Minute"],second,nano,time.UTC)
				result,err=NewDateTime(base)
			case TemporalDateTimeZone:
				date, dateErr:=NewDate(parts["Year"],time.Month(parts["Month"]),parts["Day"]);if dateErr!=nil{return Value{},fmt.Errorf("%s: %w",name,dateErr)}
				hours,minutes:=parts["ZoneHours"],parts["ZoneMinutes"]
				offset,offsetErr:=temporalZoneOffset(int64(hours),int64(minutes));if offsetErr!=nil{return Value{},fmt.Errorf("%s: invalid zone offset: %w",name,offsetErr)}
				base,_:=date.Time();base=time.Date(base.Year(),base.Month(),base.Day(),parts["Hour"],parts["Minute"],second,nano,time.FixedZone("",offset))
				result,err=NewDateTimeZone(base)
			}
			if err!=nil{return Value{},fmt.Errorf("%s: %w",name,err)}
			return TemporalValue(result)
		}}
	}
	timeComponent := func(name string, component func(time.Time) *big.Rat) *NativeFunction {
		return stdlibFunction("Time."+name, []string{"time"}, nil, func(a []Value, _ *EvaluationContext) (Value,error) {
			value,ok:=a[0].Temporal(); if !ok || value.Kind()!=TemporalTime { return Value{},fmt.Errorf("Time.%s: expected time",name) }
			t,_:=value.Time(); return NumberValue(component(t)),nil
		})
	}
	dateTimePart := func(name string, kind TemporalKind, component func(time.Time) (Value,error)) *NativeFunction {
		return stdlibFunction(name, []string{"value"}, nil, func(a []Value, _ *EvaluationContext) (Value,error) {
			value,ok:=a[0].Temporal(); if !ok || value.Kind()!=kind { return Value{},fmt.Errorf("%s: unexpected temporal kind",name) }
			t,_:=value.Time(); return component(t)
		})
	}
	dateResult := func(t time.Time) (Value,error) { value,err:=NewDate(t.Year(),t.Month(),t.Day());if err!=nil{return Value{},err};return TemporalValue(value) }
	timeResult := func(t time.Time) (Value,error) { value,err:=NewTime(t.Hour(),t.Minute(),t.Second(),t.Nanosecond());if err!=nil{return Value{},err};return TemporalValue(value) }
	numberResult := func(component func(time.Time)*big.Rat) func(time.Time)(Value,error) { return func(t time.Time)(Value,error){return NumberValue(component(t)),nil} }
	wholePart := func(v int) *big.Rat { return new(big.Rat).SetInt64(int64(v)) }
	secondPart := func(t time.Time) *big.Rat { return new(big.Rat).SetFrac(big.NewInt(int64(t.Second())*1_000_000_000+int64(t.Nanosecond())),big.NewInt(1_000_000_000)) }
	zonePart := func(t time.Time) (int,int) { _,offset:=t.Zone(); minutes:=offset/60; return minutes/60, minutes%60 }
	toUTC := stdlibFunction("DateTimeZone.ToUtc", []string{"datetimezone"}, nil, func(a []Value,_ *EvaluationContext)(Value,error){
		value,ok:=a[0].Temporal();if !ok||value.Kind()!=TemporalDateTimeZone{return Value{},ErrTypeMismatch}
		t,_:=value.Time(); result,err:=NewDateTimeZone(t.UTC());if err!=nil{return Value{},err};return TemporalValue(result)
	})
	toLocal := stdlibFunction("DateTimeZone.ToLocal", []string{"datetimezone"}, nil, func(a []Value,ctx *EvaluationContext)(Value,error){
		value,ok:=a[0].Temporal();if !ok||value.Kind()!=TemporalDateTimeZone{return Value{},ErrTypeMismatch}
		result,err:=DateTimeZoneToLocal(value,ctx.TemporalConversionContext());if err!=nil{return Value{},err};return TemporalValue(result)
	})
	timeFields:=[]string{"Hour","Minute","Second"}
	dateTimeFields:=[]string{"Year","Month","Day","Hour","Minute","Second"}
	dateTimeZoneFields:=[]string{"Year","Month","Day","Hour","Minute","Second","ZoneHours","ZoneMinutes"}
	dateRecord := stdlibFunction("Date.ToRecord", []string{"date"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
		value, ok := a[0].Temporal()
		if !ok || value.Kind() != TemporalDate { return Value{}, fmt.Errorf("Date.ToRecord: expected date") }
		t, _ := value.Time()
		return RecordValue(
			RecordField{Name: "Year", Value: NumberFromInt64(int64(t.Year()))},
			RecordField{Name: "Month", Value: NumberFromInt64(int64(t.Month()))},
			RecordField{Name: "Day", Value: NumberFromInt64(int64(t.Day()))},
		)
	})
	dateFromRecord := stdlibFunction("Date.FromRecord", []string{"dateRecord"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
		if a[0].Kind() != KindRecord { return Value{}, fmt.Errorf("Date.FromRecord: expected record") }
		read := func(name string) (int, error) {
			field, found, err := a[0].FieldWithContext(name, ctx)
			if err != nil { return 0, err }
			if !found { return 0, fmt.Errorf("Date.FromRecord: missing field %q", name) }
			n, ok := field.Number()
			if !ok || !n.IsInt() || !n.Num().IsInt64() { return 0, fmt.Errorf("Date.FromRecord: field %q must be an integer", name) }
			v := n.Num().Int64()
			if int64(int(v)) != v { return 0, fmt.Errorf("Date.FromRecord: field %q is outside integer range", name) }
			return int(v), nil
		}
		year, err := read("Year"); if err != nil { return Value{}, err }
		month, err := read("Month"); if err != nil { return Value{}, err }
		day, err := read("Day"); if err != nil { return Value{}, err }
		result, err := NewDate(year, time.Month(month), day)
		if err != nil { return Value{}, fmt.Errorf("Date.FromRecord: %w", err) }
		return TemporalValue(result)
	})
	dateComponent := func(name string, component func(time.Time) int) *NativeFunction {
		return stdlibFunction("Date."+name, []string{"date"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			value, ok := a[0].Temporal()
			if !ok || value.Kind() != TemporalDate { return Value{}, fmt.Errorf("Date.%s: expected date", name) }
			t, _ := value.Time()
			return NumberFromInt64(int64(component(t))), nil
		})
	}
	dayOfWeek := stdlibFunctionWithOptional("Date.DayOfWeek", []string{"date", "firstDayOfWeek"}, []int{1}, func(a []Value, _ *EvaluationContext) (Value, error) {
		value, ok := a[0].Temporal()
		if !ok || value.Kind() != TemporalDate { return Value{}, fmt.Errorf("Date.DayOfWeek: expected date") }
		first := int64(0)
		if len(a) > 1 && a[1].Kind() != KindNull {
			n, valid := a[1].Number()
			if !valid || !n.IsInt() || !n.Num().IsInt64() { return Value{}, fmt.Errorf("Date.DayOfWeek: firstDayOfWeek must be an integer from 0 to 6") }
			first = n.Num().Int64()
		}
		if first < 0 || first > 6 { return Value{}, fmt.Errorf("Date.DayOfWeek: firstDayOfWeek must be from 0 to 6") }
		t, _ := value.Time()
		weekday := int64(t.Weekday())
		return NumberFromInt64((weekday-first+7)%7), nil
	})
	dateBoundary := func(name string, boundary func(time.Time) time.Time) *NativeFunction {
		return stdlibFunction("Date."+name, []string{"dateTime"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			value, ok := a[0].Temporal()
			if !ok || (value.Kind() != TemporalDate && value.Kind() != TemporalDateTime && value.Kind() != TemporalDateTimeZone) {
				return Value{}, fmt.Errorf("Date.%s: expected date, datetime, or datetimezone", name)
			}
			base, _ := value.Time()
			resultTime := boundary(base)
			switch value.Kind() {
			case TemporalDate:
				result, err := NewDate(resultTime.Year(), resultTime.Month(), resultTime.Day())
				if err != nil { return Value{}, fmt.Errorf("Date.%s: %w", name, err) }
				return TemporalValue(result)
			case TemporalDateTime:
				result, err := NewDateTime(resultTime)
				if err != nil { return Value{}, fmt.Errorf("Date.%s: %w", name, err) }
				return TemporalValue(result)
			default:
				result, err := NewDateTimeZone(resultTime)
				if err != nil { return Value{}, fmt.Errorf("Date.%s: %w", name, err) }
				return TemporalValue(result)
			}
		})
	}
	dateAddWeeks := stdlibFunction("Date.AddWeeks", []string{"date","numberOfWeeks"}, nil, func(a []Value,_ *EvaluationContext)(Value,error){
		value,ok:=a[0].Temporal();if !ok||(value.Kind()!=TemporalDate&&value.Kind()!=TemporalDateTime&&value.Kind()!=TemporalDateTimeZone){return Value{},fmt.Errorf("Date.AddWeeks: expected date, datetime, or datetimezone")}
		n,ok:=a[1].Number();if !ok||!n.IsInt()||!n.Num().IsInt64(){return Value{},fmt.Errorf("Date.AddWeeks numberOfWeeks must be an int64 integer")}
		weeks:=n.Num().Int64();if weeks < -521722 || weeks > 521722{return Value{},fmt.Errorf("Date.AddWeeks amount is outside supported date range")}
		t,_:=value.Time();t=t.AddDate(0,0,int(weeks*7))
		switch value.Kind(){
		case TemporalDate: result,err:=NewDate(t.Year(),t.Month(),t.Day());if err!=nil{return Value{},err};return TemporalValue(result)
		case TemporalDateTime: result,err:=NewDateTime(t);if err!=nil{return Value{},err};return TemporalValue(result)
		default: result,err:=NewDateTimeZone(t);if err!=nil{return Value{},err};return TemporalValue(result)
		}
	})
	temporalBoundary := func(name string, boundary func(time.Time) time.Time) *NativeFunction {
		return stdlibFunction("Date."+name, []string{"dateTime"}, nil, func(a []Value,_ *EvaluationContext)(Value,error){
			value,ok:=a[0].Temporal(); if !ok || (value.Kind()!=TemporalDate && value.Kind()!=TemporalDateTime && value.Kind()!=TemporalDateTimeZone) { return Value{},fmt.Errorf("Date.%s: expected date, datetime, or datetimezone",name) }
			t,_:=value.Time()
			resultTime:=boundary(t)
			switch value.Kind() {
			case TemporalDate:
				result,err:=NewDate(resultTime.Year(),resultTime.Month(),resultTime.Day());if err!=nil{return Value{},err};return TemporalValue(result)
			case TemporalDateTime:
				result,err:=NewDateTime(resultTime);if err!=nil{return Value{},err};return TemporalValue(result)
			default:
				result,err:=NewDateTimeZone(resultTime);if err!=nil{return Value{},err};return TemporalValue(result)
			}
		})
	}
	weekBoundary := func(name string, end bool) *NativeFunction {
		return stdlibFunctionWithOptional("Date."+name, []string{"dateTime","firstDayOfWeek"}, []int{1}, func(a []Value,_ *EvaluationContext)(Value,error){
			value,ok:=a[0].Temporal();if !ok || (value.Kind()!=TemporalDate&&value.Kind()!=TemporalDateTime&&value.Kind()!=TemporalDateTimeZone){return Value{},fmt.Errorf("Date.%s: expected date, datetime, or datetimezone",name)}
			first:=int64(0)
			if len(a)>1&&a[1].Kind()!=KindNull { n,valid:=a[1].Number();if !valid||!n.IsInt()||!n.Num().IsInt64(){return Value{},fmt.Errorf("Date.%s: firstDayOfWeek must be an integer from 0 to 6",name)};first=n.Num().Int64() }
			if first<0||first>6{return Value{},fmt.Errorf("Date.%s: firstDayOfWeek must be from 0 to 6",name)}
			t,_:=value.Time();delta:=(int64(t.Weekday())-first+7)%7
			start:=time.Date(t.Year(),t.Month(),t.Day(),0,0,0,0,t.Location()).AddDate(0,0,-int(delta))
			if end { start=start.AddDate(0,0,7).Add(-100*time.Nanosecond) }
			switch value.Kind() {
			case TemporalDate:
				if end { start=time.Date(start.Year(),start.Month(),start.Day(),0,0,0,0,time.UTC) }
				result,err:=NewDate(start.Year(),start.Month(),start.Day());if err!=nil{return Value{},err};return TemporalValue(result)
			case TemporalDateTime:
				result,err:=NewDateTime(start);if err!=nil{return Value{},err};return TemporalValue(result)
			default:
				result,err:=NewDateTimeZone(start);if err!=nil{return Value{},err};return TemporalValue(result)
			}
		})
	}
	startOfWeek:=weekBoundary("StartOfWeek",false)
	endOfWeek:=weekBoundary("EndOfWeek",true)
	startOfQuarter:=temporalBoundary("StartOfQuarter",func(t time.Time)time.Time{month:=time.Month(((int(t.Month())-1)/3)*3+1);return time.Date(t.Year(),month,1,0,0,0,0,t.Location())})
	endOfQuarter:=temporalBoundary("EndOfQuarter",func(t time.Time)time.Time{month:=time.Month(((int(t.Month())-1)/3)*3+4);return time.Date(t.Year(),month,1,0,0,0,0,t.Location()).Add(-100*time.Nanosecond)})
	startOfDay:=temporalBoundary("StartOfDay",func(t time.Time)time.Time{return time.Date(t.Year(),t.Month(),t.Day(),0,0,0,0,t.Location())})
	endOfDay:=temporalBoundary("EndOfDay",func(t time.Time)time.Time{return time.Date(t.Year(),t.Month(),t.Day()+1,0,0,0,0,t.Location()).Add(-100*time.Nanosecond)})
	startOfMonth := dateBoundary("StartOfMonth", func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
	})
	endOfMonth := dateBoundary("EndOfMonth", func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month()+1, 0, 23, 59, 59, 999999900, t.Location())
	})
	startOfYear := dateBoundary("StartOfYear", func(t time.Time) time.Time {
		return time.Date(t.Year(), time.January, 1, 0, 0, 0, 0, t.Location())
	})
	endOfYear := dateBoundary("EndOfYear", func(t time.Time) time.Time {
		return time.Date(t.Year(), time.December, 31, 23, 59, 59, 999999900, t.Location())
	})
	weekNumber := func(name string, monthOnly bool) *NativeFunction {
		return stdlibFunctionWithOptional("Date."+name, []string{"date", "firstDayOfWeek"}, []int{1}, func(a []Value, _ *EvaluationContext) (Value, error) {
			value, ok := a[0].Temporal()
			if !ok || value.Kind() != TemporalDate { return Value{}, fmt.Errorf("Date.%s: expected date", name) }
			first := int64(0)
			if len(a) > 1 && a[1].Kind() != KindNull {
				n, valid := a[1].Number()
				if !valid || !n.IsInt() || !n.Num().IsInt64() { return Value{}, fmt.Errorf("Date.%s: firstDayOfWeek must be an integer from 0 to 6", name) }
				first = n.Num().Int64()
			}
			if first < 0 || first > 6 { return Value{}, fmt.Errorf("Date.%s: firstDayOfWeek must be from 0 to 6", name) }
			t, _ := value.Time()
			periodStart := time.Date(t.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
			if monthOnly { periodStart = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC) }
			offset := (int64(periodStart.Weekday()) - first + 7) % 7
			week := (int64(t.YearDay()) - 1)
			if monthOnly { week = int64(t.Day() - 1) }
			week = (week + offset) / 7 + 1
			return NumberFromInt64(week), nil
		})
	}
	addQuarters := stdlibFunction("Date.AddQuarters", []string{"date", "numberOfQuarters"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
		n, ok := a[1].Number()
		if !ok || !n.IsInt() || !n.Num().IsInt64() { return Value{}, fmt.Errorf("Date.AddQuarters amount must be an integer") }
		quarters := n.Num().Int64()
		if quarters < -40000 || quarters > 40000 { return Value{}, fmt.Errorf("Date.AddQuarters amount is outside supported date range") }
		months := NumberFromInt64(quarters * 3)
		monthAdder := dateAdd("Date.AddQuarters", "months")
		return monthAdder.Call([]Value{a[0], months}), nil
	})
	dateFunctions := []*NativeFunction{
		dateRecord, dateFromRecord, startOfMonth, endOfMonth, startOfYear, endOfYear, weekNumber("WeekOfYear", false), weekNumber("WeekOfMonth", true), addQuarters,
		dateComponent("Day", func(t time.Time) int { return t.Day() }),
		dateComponent("Month", func(t time.Time) int { return int(t.Month()) }),
		dateComponent("Year", func(t time.Time) int { return t.Year() }),
		dateComponent("DayOfYear", func(t time.Time) int { return t.YearDay() }),
		dateComponent("DaysInMonth", func(t time.Time) int { return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day() }),
		dateComponent("QuarterOfYear", func(t time.Time) int { return (int(t.Month())-1)/3+1 }),
		dayOfWeek,
	}
	return map[string][]*NativeFunction{
		"Date": append([]*NativeFunction{formatFn("Date.ToText",TemporalDate),dateAdd("Date.AddDays","days"),dateAddWeeks,dateAdd("Date.AddMonths","months"),dateAdd("Date.AddYears","years"),startOfWeek,endOfWeek,startOfQuarter,endOfQuarter,startOfDay,endOfDay}, dateFunctions...),
		"Time":{formatFn("Time.ToText",TemporalTime), timeAdd, timeComponent("Hour",func(t time.Time)*big.Rat{return wholePart(t.Hour())}), timeComponent("Minute",func(t time.Time)*big.Rat{return wholePart(t.Minute())}), timeComponent("Second",secondPart), temporalRecord("Time.ToRecord",TemporalTime,timeFields), temporalFromRecord("Time.FromRecord",TemporalTime,timeFields)},
		"DateTime":{formatFn("DateTime.ToText",TemporalDateTime),addZone, dateTimePart("DateTime.Date",TemporalDateTime,dateResult), dateTimePart("DateTime.Time",TemporalDateTime,timeResult), temporalRecord("DateTime.ToRecord",TemporalDateTime,dateTimeFields), temporalFromRecord("DateTime.FromRecord",TemporalDateTime,dateTimeFields)},
		"DateTimeZone":{formatFn("DateTimeZone.ToText",TemporalDateTimeZone),removeZone,switchZone,toUTC,toLocal, dateTimePart("DateTimeZone.Date",TemporalDateTimeZone,dateResult), dateTimePart("DateTimeZone.Time",TemporalDateTimeZone,timeResult), dateTimePart("DateTimeZone.ZoneHours",TemporalDateTimeZone,numberResult(func(t time.Time)*big.Rat{h,_:=zonePart(t);return wholePart(h)})), dateTimePart("DateTimeZone.ZoneMinutes",TemporalDateTimeZone,numberResult(func(t time.Time)*big.Rat{_,m:=zonePart(t);return wholePart(m)})), temporalRecord("DateTimeZone.ToRecord",TemporalDateTimeZone,dateTimeZoneFields), temporalFromRecord("DateTimeZone.FromRecord",TemporalDateTimeZone,dateTimeZoneFields)},
		"Duration":durationFunctions,
	}
}

func temporalTimeFromNumberDays(number *big.Rat) (Temporal, error) {
	if number == nil {
		return Temporal{}, fmt.Errorf("%w: time serial must be a number", ErrTypeMismatch)
	}
	// M numeric time values represent a fraction of a day. Reduce modulo one
	// day so negative and multi-day values retain only their clock component.
	nanos := new(big.Rat).Mul(number, new(big.Rat).SetInt64(86_400_000_000_000))
	if !nanos.IsInt() {
		return Temporal{}, fmt.Errorf("time serial precision exceeds nanosecond resolution")
	}
	total := new(big.Int).Mod(new(big.Int).Set(nanos.Num()), big.NewInt(86_400_000_000_000))
	if total.Sign() < 0 {
		total.Add(total, big.NewInt(86_400_000_000_000))
	}
	value := total.Int64()
	hour := int(value / 3_600_000_000_000)
	value %= 3_600_000_000_000
	minute := int(value / 60_000_000_000)
	value %= 60_000_000_000
	second := int(value / 1_000_000_000)
	nanosecond := int(value % 1_000_000_000)
	return NewTime(hour, minute, second, nanosecond)
}

const temporalSerialEpochYear = 1899
const temporalSerialEpochMonth = time.December
const temporalSerialEpochDay = 30
const temporalNanosecondsPerDay int64 = 86_400_000_000_000

// temporalSerialParts decomposes an exact M numeric date serial into a
// mathematical floor day count and a non-negative fractional day.
func temporalSerialParts(number *big.Rat) (*big.Int, *big.Rat, error) {
	if number == nil {
		return nil, nil, fmt.Errorf("%w: temporal serial must be numeric", ErrTypeMismatch)
	}
	day := new(big.Int).Quo(number.Num(), number.Denom())
	remainder := new(big.Rat).Sub(number, new(big.Rat).SetInt(day))
	if remainder.Sign() < 0 {
		day.Sub(day, big.NewInt(1))
		remainder.Add(remainder, big.NewRat(1, 1))
	}
	return day, remainder, nil
}

func temporalDateFromNumber(number *big.Rat) (Temporal, error) {
	days, _, err := temporalSerialParts(number)
	if err != nil { return Temporal{}, err }
	epoch := time.Date(temporalSerialEpochYear, temporalSerialEpochMonth, temporalSerialEpochDay, 0, 0, 0, 0, time.UTC)
	if !days.IsInt64() || days.Int64() < -693593 || days.Int64() > 2958465 { return Temporal{}, fmt.Errorf("date serial outside supported calendar range") }
	value := epoch.AddDate(0, 0, int(days.Int64()))
	return NewDate(value.Year(), value.Month(), value.Day())
}

func temporalDateTimeFromNumber(number *big.Rat) (Temporal, error) {
	days, fraction, err := temporalSerialParts(number)
	if err != nil { return Temporal{}, err }
	nanos := new(big.Rat).Mul(fraction, new(big.Rat).SetInt64(temporalNanosecondsPerDay))
	if !nanos.IsInt() { return Temporal{}, fmt.Errorf("datetime serial precision exceeds nanosecond resolution") }
	if !days.IsInt64() || days.Int64() < -693593 || days.Int64() > 2958465 { return Temporal{}, fmt.Errorf("datetime serial outside supported calendar range") }
	epoch := time.Date(temporalSerialEpochYear, temporalSerialEpochMonth, temporalSerialEpochDay, 0, 0, 0, 0, time.UTC)
	value := epoch.AddDate(0, 0, int(days.Int64())).Add(time.Duration(nanos.Num().Int64()))
	return NewDateTime(value)
}
