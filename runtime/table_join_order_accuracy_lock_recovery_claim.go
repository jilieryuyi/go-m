package runtime

import (
	"errors"
	"fmt"
	"os"
)

// claimJoinAccuracyRecovery reserves an exclusive recovery claim next to the
// lock so concurrent recoveries cannot both observe a stale lock.
func claimJoinAccuracyRecovery(lockPath string) (func() error, error) {
	claimPath := lockPath + ".claim"
	file, err := os.OpenFile(claimPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("another Join accuracy lock recovery is in progress")
		}
		return nil, fmt.Errorf("create Join accuracy lock recovery claim: %w", err)
	}
	if closeErr := file.Close(); closeErr != nil {
		_ = os.Remove(claimPath)
		return nil, fmt.Errorf("close Join accuracy lock recovery claim: %w", closeErr)
	}
	return func() error {
		if err := os.Remove(claimPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("release Join accuracy lock recovery claim: %w", err)
		}
		return nil
	}, nil
}

