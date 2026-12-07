package runtime

import (
	"errors"
	"fmt"
)

var (
	ErrResourceRecoveryTaskConsumerWALLockRecoveryConfirmationRequiredV1 = errors.New("explicit WAL lock recovery confirmation is required")
	ErrResourceRecoveryTaskConsumerWALLockRecoveryNotStaleV1 = errors.New("WAL lock owner is not proven stale")
	ErrResourceRecoveryTaskConsumerWALLockRecoveryUnsupportedV1 = errors.New("WAL lock recovery is unsupported on this platform")
)

// RecoverFileResourceRecoveryTaskConsumerWALLockV1 preserves a proven-stale
// writer lock under a unique quarantine name. The caller must pass the report
// previously inspected and explicitly set confirm to true. The report is not
// an authorization token: the owner and inode are revalidated under the
// writer lifecycle gate before any namespace mutation.
func RecoverFileResourceRecoveryTaskConsumerWALLockV1(
	path string,
	expected ResourceRecoveryTaskConsumerWALLockOwnerReportV1,
	confirm bool,
) (string, error) {
	if !confirm {
		return "", ErrResourceRecoveryTaskConsumerWALLockRecoveryConfirmationRequiredV1
	}
	if expected.State != ResourceRecoveryTaskConsumerWALLockOwnerExitedV1 &&
		expected.State != ResourceRecoveryTaskConsumerWALLockOwnerPIDReusedV1 &&
		expected.State != ResourceRecoveryTaskConsumerWALLockOwnerBootMismatchV1 {
		return "", fmt.Errorf("%w: state=%q", ErrResourceRecoveryTaskConsumerWALLockRecoveryNotStaleV1, expected.State)
	}
	return recoverFileResourceRecoveryTaskConsumerWALLockPlatformV1(path, expected)
}
