package runtime

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const resourceRecoveryTaskConsumerWALStreamIDMaxBytesV1 = 256

// validateResourceRecoveryTaskConsumerWALStreamIDV1 enforces a canonical,
// portable stream identity. Empty is accepted only by legacy call paths.
func validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID string, allowEmpty bool) error {
	if streamID == "" {
		if allowEmpty { return nil }
		return fmt.Errorf("WAL stream ID must not be empty")
	}
	if !utf8.ValidString(streamID) { return fmt.Errorf("WAL stream ID must be valid UTF-8") }
	if len(streamID) > resourceRecoveryTaskConsumerWALStreamIDMaxBytesV1 {
		return fmt.Errorf("WAL stream ID exceeds %d bytes", resourceRecoveryTaskConsumerWALStreamIDMaxBytesV1)
	}
	if strings.TrimSpace(streamID) != streamID {
		return fmt.Errorf("WAL stream ID must not contain leading or trailing whitespace")
	}
	for _, r := range streamID {
		if unicode.IsControl(r) {
			return fmt.Errorf("WAL stream ID must not contain control characters")
		}
	}
	return nil
}
