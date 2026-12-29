package runtime

import "time"

// TemporalConversionContext makes environment-dependent temporal conversions
// explicit. Power Query Online uses UTC for local-zone conversions; hosts that
// emulate a desktop environment can inject their own location. The context is
// immutable and safe to share between concurrent evaluations.
type TemporalConversionContext struct {
	zone *time.Location
}

// NewTemporalConversionContext creates a conversion policy using location.
// A nil location selects UTC, the deterministic Power Query Online policy.
func NewTemporalConversionContext(location *time.Location) TemporalConversionContext {
	if location == nil { location = time.UTC }
	return TemporalConversionContext{zone: location}
}

// DefaultTemporalConversionContext returns the deterministic UTC policy.
func DefaultTemporalConversionContext() TemporalConversionContext {
	return TemporalConversionContext{zone: time.UTC}
}

func (c TemporalConversionContext) location() *time.Location {
	if c.zone == nil { return time.UTC }
	return c.zone
}
