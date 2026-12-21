package runtime

import (
	"fmt"
	"strings"
	"time"
)

// TemporalKind identifies the distinct temporal domains in the M value model.
// Date and Time deliberately remain distinct from DateTime: a time-only value
// must not acquire an accidental calendar date during parsing or conversion.
type TemporalKind uint8

const (
	TemporalDate TemporalKind = iota + 1
	TemporalTime
	TemporalDateTime
	TemporalDateTimeZone
)

// Temporal is an immutable-by-convention temporal scalar. Date values are
// normalized to midnight UTC; Time values use a fixed reference date in UTC;
// DateTime stores wall-clock fields without a zone; DateTimeZone stores wall-clock
// fields with a frozen numeric UTC offset (not a geographic/DST-aware zone).
// Accessors return value copies.
type Temporal struct {
	kind TemporalKind
	value time.Time
}

func NewDate(year int, month time.Month, day int) (Temporal, error) {
	if year < 1 || year > 9999 { return Temporal{}, fmt.Errorf("date year must be between 1 and 9999") }
	value := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if value.Year() != year || value.Month() != month || value.Day() != day {
		return Temporal{}, fmt.Errorf("invalid calendar date %04d-%02d-%02d", year, month, day)
	}
	return Temporal{kind: TemporalDate, value: value}, nil
}

func NewTime(hour, minute, second, nanosecond int) (Temporal, error) {
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 || second < 0 || second > 59 || nanosecond < 0 || nanosecond >= 1e9 {
		return Temporal{}, fmt.Errorf("invalid time components")
	}
	value := time.Date(1, time.January, 1, hour, minute, second, nanosecond, time.UTC)
	return Temporal{kind: TemporalTime, value: value}, nil
}

func NewDateTime(value time.Time) (Temporal, error) {
	if value.Year() < 1 || value.Year() > 9999 { return Temporal{}, fmt.Errorf("datetime year must be between 1 and 9999") }
	// M datetime is a wall-clock value without a time-zone component. Keep
	// its calendar/clock fields and normalize the Go representation to UTC.
	wallClock := time.Date(value.Year(), value.Month(), value.Day(), value.Hour(), value.Minute(), value.Second(), value.Nanosecond(), time.UTC)
	return Temporal{kind: TemporalDateTime, value: wallClock}, nil
}

func NewDateTimeZone(value time.Time) (Temporal, error) {
	if value.Year() < 1 || value.Year() > 9999 { return Temporal{}, fmt.Errorf("datetimezone year must be between 1 and 9999") }
	_, offset := value.Zone()
	if offset < -14*60*60 || offset > 14*60*60 { return Temporal{}, fmt.Errorf("datetimezone offset must be within ±14 hours") }
	if offset%60 != 0 { return Temporal{}, fmt.Errorf("datetimezone offset must have whole-minute precision") }
	// M DateTimeZone stores an explicit offset, not a geographic time zone.
	// Freeze the offset at construction so later calendar arithmetic cannot
	// silently apply Go's named-zone DST rules and change the value's offset.
	fixed := time.FixedZone("", offset)
	wallClock := time.Date(value.Year(), value.Month(), value.Day(), value.Hour(), value.Minute(), value.Second(), value.Nanosecond(), fixed)
	return Temporal{kind: TemporalDateTimeZone, value: wallClock}, nil
}

func (t Temporal) Kind() TemporalKind { return t.kind }
func (t Temporal) IsValid() bool { return t.kind >= TemporalDate && t.kind <= TemporalDateTimeZone }
func (t Temporal) Time() (time.Time, bool) {
	if !t.IsValid() { return time.Time{}, false }
	return t.value, true
}

// compareTemporalScalars is the canonical ordering primitive for temporal
// values. DateTimeZone compares absolute instants; the other temporal domains
// compare their normalized wall-clock representation. Domains are never mixed.
func compareTemporalScalars(left, right Temporal) (int, error) {
	if !left.IsValid() || !right.IsValid() || left.Kind() != right.Kind() {
		return 0, fmt.Errorf("%w: temporal comparison requires matching temporal domains", ErrTypeMismatch)
	}
	lt, _ := left.Time()
	rt, _ := right.Time()
	if left.Kind() == TemporalDateTimeZone {
		lt = lt.UTC()
		rt = rt.UTC()
	}
	if lt.Before(rt) {
		return -1, nil
	}
	if lt.After(rt) {
		return 1, nil
	}
	return 0, nil
}

// ParseDateText accepts unambiguous ISO dates by default. A named culture
// enables a deliberately small, deterministic set of localized date layouts.
func ParseDateText(input, culture string) (Temporal, error) {
	input = strings.TrimSpace(input)
	layouts, err := temporalDateLayouts(culture)
	if err != nil { return Temporal{}, err }
	for _, layout := range layouts {
		parsed, parseErr := time.ParseInLocation(layout, input, time.UTC)
		if parseErr == nil { return NewDate(parsed.Year(), parsed.Month(), parsed.Day()) }
	}
	return Temporal{}, fmt.Errorf("invalid date text %q for culture %q", input, culture)
}

func ParseTimeText(input string) (Temporal, error) {
	input = strings.TrimSpace(input)
	for _, layout := range []string{"15:04:05.999999999", "15:04:05", "15:04"} {
		parsed, err := time.Parse(layout, input)
		if err == nil { return NewTime(parsed.Hour(), parsed.Minute(), parsed.Second(), parsed.Nanosecond()) }
	}
	return Temporal{}, fmt.Errorf("invalid time text %q", input)
}

func ParseDateTimeText(input, culture string) (Temporal, error) {
	input = strings.TrimSpace(input)
	input = strings.Replace(input, "T", " ", 1)
	layouts, err := temporalDateTimeLayouts(culture, false)
	if err != nil { return Temporal{}, err }
	for _, layout := range layouts {
		parsed, parseErr := time.ParseInLocation(layout, input, time.UTC)
		if parseErr == nil { return NewDateTime(parsed) }
	}
	return Temporal{}, fmt.Errorf("invalid datetime text %q for culture %q", input, culture)
}

func ParseDateTimeZoneText(input string) (Temporal, error) {
	input = strings.TrimSpace(input)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		parsed, err := time.Parse(layout, input)
		if err == nil { return NewDateTimeZone(parsed) }
	}
	return Temporal{}, fmt.Errorf("invalid datetimezone text %q; an explicit RFC3339 offset is required", input)
}

func temporalDateLayouts(culture string) ([]string, error) {
	switch strings.ToLower(strings.ReplaceAll(culture, "_", "-")) {
	case "", "iv", "invariant", "en-us", "en":
		return []string{"2006-01-02", "1/2/2006"}, nil
	case "de-de", "de":
		return []string{"02.01.2006", "2006-01-02"}, nil
	case "fr-fr", "fr":
		return []string{"02/01/2006", "2006-01-02"}, nil
	default:
		return nil, fmt.Errorf("unsupported temporal culture %q", culture)
	}
}

func temporalDateTimeLayouts(culture string, withOffset bool) ([]string, error) {
	dateLayouts, err := temporalDateLayouts(culture)
	if err != nil { return nil, err }
	var layouts []string
	for _, dateLayout := range dateLayouts {
		layouts = append(layouts, dateLayout+" 15:04:05.999999999", dateLayout+" 15:04:05", dateLayout+" 15:04")
	}
	if withOffset { layouts = append(layouts, time.RFC3339Nano, time.RFC3339) }
	return layouts, nil
}

// temporalZoneOffset validates the signed hour/minute components used by M
// DateTimeZone constructors and records. Both components describe one signed
// offset; allowing opposing signs makes the record representation ambiguous.
func temporalZoneOffset(hours, minutes int64) (int, error) {
	if hours < -14 || hours > 14 || minutes < -59 || minutes > 59 {
		return 0, fmt.Errorf("timezone offset components are outside supported range")
	}
	if (hours < 0 && minutes > 0) || (hours > 0 && minutes < 0) {
		return 0, fmt.Errorf("timezone offset hour and minute components must have the same sign")
	}
	totalMinutes := hours*60 + minutes
	if totalMinutes < -14*60 || totalMinutes > 14*60 {
		return 0, fmt.Errorf("timezone offset must be within ±14 hours")
	}
	return int(totalMinutes * 60), nil
}

// String returns a stable ISO-oriented representation for diagnostics and
// host adapters. It does not perform culture-dependent formatting.
func (t Temporal) String() string {
	if !t.IsValid() { return "<invalid-temporal>" }
	switch t.kind {
	case TemporalDate:
		return t.value.Format("2006-01-02")
	case TemporalTime:
		if t.value.Nanosecond() == 0 { return t.value.Format("15:04:05") }
		return strings.TrimRight(strings.TrimRight(t.value.Format("15:04:05.000000000"), "0"), ".")
	case TemporalDateTime:
		if t.value.Nanosecond() == 0 { return t.value.Format("2006-01-02T15:04:05") }
		return strings.TrimRight(strings.TrimRight(t.value.Format("2006-01-02T15:04:05.000000000"), "0"), ".")
	case TemporalDateTimeZone:
		return t.value.Format(time.RFC3339Nano)
	default:
		return "<invalid-temporal>"
	}
}


// ParseDateTimeZoneTextWithCultureAndContext parses an explicit-offset ISO
// value first. If the input has no offset, it parses the culture-specific
// wall-clock form in the injected conversion location and freezes that
// location's offset into the resulting DateTimeZone value.
func ParseDateTimeZoneTextWithCultureAndContext(input, culture string, context TemporalConversionContext) (Temporal, error) {
	input = strings.TrimSpace(input)
	if value, err := ParseDateTimeZoneText(input); err == nil {
		return value, nil
	}

	localized := strings.Replace(input, "T", " ", 1)
	layouts, err := temporalDateTimeLayouts(culture, false)
	if err != nil {
		return Temporal{}, err
	}
	location := context.location()
	var lastParseErr error
	for _, layout := range layouts {
		wallClock, parseErr := time.ParseInLocation(layout, localized, time.UTC)
		if parseErr != nil {
			lastParseErr = parseErr
			continue
		}
		resolved, resolveErr := resolveLocalDateTimeZone(wallClock, location)
		if resolveErr != nil {
			return Temporal{}, fmt.Errorf("datetimezone text %q: %w", input, resolveErr)
		}
		return NewDateTimeZone(resolved)
	}
	if lastParseErr != nil {
		return Temporal{}, fmt.Errorf("invalid datetimezone text %q for culture %q: %w", input, culture, lastParseErr)
	}
	return Temporal{}, fmt.Errorf("invalid datetimezone text %q for culture %q; expected an explicit RFC3339 offset or a culture-specific local datetime", input, culture)
}

// resolveLocalDateTimeZone maps wall-clock fields to exactly one instant in a
// location. It rejects DST gaps (zero matching instants) and overlaps (more
// than one matching instant) instead of relying on time.ParseInLocation's
// implementation-dependent choice or normalization.
func resolveLocalDateTimeZone(wallClock time.Time, location *time.Location) (time.Time, error) {
	if location == nil {
		location = time.UTC
	}
	wallClock = time.Date(wallClock.Year(), wallClock.Month(), wallClock.Day(), wallClock.Hour(), wallClock.Minute(), wallClock.Second(), wallClock.Nanosecond(), time.UTC)
	// A valid UTC offset must be discoverable from the zone rules near the
	// requested wall-clock date. Sampling a broad window also covers date-line
	// changes and non-hour DST transitions in historical IANA data.
	const window = 48 * time.Hour
	const step = time.Hour
	offsets := make(map[int]struct{})
	for delta := -window; delta <= window; delta += step {
		_, offset := wallClock.Add(delta).In(location).Zone()
		offsets[offset] = struct{}{}
	}
	matches := make([]time.Time, 0, 2)
	for offset := range offsets {
		candidate := wallClock.Add(-time.Duration(offset) * time.Second)
		local := candidate.In(location)
		if local.Year() == wallClock.Year() && local.Month() == wallClock.Month() &&
			local.Day() == wallClock.Day() && local.Hour() == wallClock.Hour() &&
			local.Minute() == wallClock.Minute() && local.Second() == wallClock.Second() &&
			local.Nanosecond() == wallClock.Nanosecond() {
			matches = append(matches, candidate)
		}
	}
	switch len(matches) {
	case 0:
		return time.Time{}, fmt.Errorf("local wall-clock time does not exist in timezone %q (DST gap)", location.String())
	case 1:
		return matches[0].In(location), nil
	default:
		return time.Time{}, fmt.Errorf("local wall-clock time is ambiguous in timezone %q (DST overlap); provide an explicit UTC offset", location.String())
	}
}


// DateTimeZoneFromTemporal attaches the conversion context's local-zone policy
// when converting a Date, Time, or DateTime into DateTimeZone. Existing
// DateTimeZone values retain their explicit offset and instant.
func DateTimeZoneFromTemporal(value Temporal, context TemporalConversionContext) (Temporal, error) {
	if !value.IsValid() {
		return Temporal{}, fmt.Errorf("DateTimeZone.From: invalid temporal value")
	}
	base, _ := value.Time()
	if value.Kind() == TemporalDateTimeZone {
		return NewDateTimeZone(base)
	}
	location := context.location()
	var wallClock time.Time
	switch value.Kind() {
	case TemporalDate:
		wallClock = time.Date(base.Year(), base.Month(), base.Day(), 0, 0, 0, 0, time.UTC)
	case TemporalTime:
		wallClock = time.Date(1899, time.December, 30, base.Hour(), base.Minute(), base.Second(), base.Nanosecond(), time.UTC)
	case TemporalDateTime:
		wallClock = time.Date(base.Year(), base.Month(), base.Day(), base.Hour(), base.Minute(), base.Second(), base.Nanosecond(), time.UTC)
	default:
		return Temporal{}, fmt.Errorf("DateTimeZone.From: unsupported temporal kind %d", value.Kind())
	}
	resolved, err := resolveLocalDateTimeZone(wallClock, location)
	if err != nil {
		return Temporal{}, fmt.Errorf("DateTimeZone.From: %w", err)
	}
	return NewDateTimeZone(resolved)
}


// DateTimeZoneToLocal converts a DateTimeZone instant into the location selected
// by the temporal conversion context. The returned value freezes the resulting
// offset, as required by the M DateTimeZone scalar representation.
func DateTimeZoneToLocal(value Temporal, context TemporalConversionContext) (Temporal, error) {
	if !value.IsValid() || value.Kind() != TemporalDateTimeZone {
		return Temporal{}, fmt.Errorf("DateTimeZone.ToLocal: expected datetimezone")
	}
	instant, _ := value.Time()
	return NewDateTimeZone(instant.In(context.location()))
}
