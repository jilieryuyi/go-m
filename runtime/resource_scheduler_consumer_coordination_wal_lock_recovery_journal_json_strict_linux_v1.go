//go:build linux

package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// rejectDuplicateWALRecoveryJournalJSONKeysV1 rejects duplicate object keys at
// every nesting level. encoding/json otherwise accepts duplicates and silently
// keeps the last value, making durable identity fields ambiguous. Keys that
// differ only by case are also rejected because encoding/json matches struct
// field names case-insensitively.
func rejectDuplicateWALRecoveryJournalJSONKeysV1(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := consumeWALRecoveryJournalJSONValueV1(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing JSON value")
		}
		return fmt.Errorf("invalid trailing JSON: %w", err)
	}
	return nil
}

func consumeWALRecoveryJournalJSONValueV1(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return fmt.Errorf("object key is not a string")
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("duplicate object key %q", key)
			}
			for previous := range seen {
				if strings.EqualFold(previous, key) {
					return fmt.Errorf("case-insensitive duplicate object key %q conflicts with %q", key, previous)
				}
			}
			seen[key] = struct{}{}
			if err := consumeWALRecoveryJournalJSONValueV1(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim('}') {
			return fmt.Errorf("unterminated JSON object")
		}
	case '[':
		for decoder.More() {
			if err := consumeWALRecoveryJournalJSONValueV1(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim(']') {
			return fmt.Errorf("unterminated JSON array")
		}
	default:
		return fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
	return nil
}
