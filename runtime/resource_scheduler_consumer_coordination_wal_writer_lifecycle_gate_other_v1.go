//go:build !linux

package runtime

import (
	"path/filepath"
	"strings"
	"sync"
)

// Non-Linux platforms do not yet have the crash-released cross-process gate
// used by Linux. They still need an in-process lifecycle gate: repository
// instances in the same process must not observe a journal while another
// instance is recovering its interrupted tail.
var resourceRecoveryTaskConsumerWALWriterLifecycleGatesV1 sync.Map

func acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(directory string) (func() error, error) {
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	// Windows paths are case-insensitive. Normalizing the key keeps separate
	// repository instances pointed at the same directory on one gate.
	key := filepath.Clean(absolute)
	if filepath.Separator == '\\\\' {
		key = strings.ToLower(key)
	}
	value, _ := resourceRecoveryTaskConsumerWALWriterLifecycleGatesV1.LoadOrStore(key, &sync.Mutex{})
	gate := value.(*sync.Mutex)
	gate.Lock()
	return func() error {
		gate.Unlock()
		return nil
	}, nil
}
