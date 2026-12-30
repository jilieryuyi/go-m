//go:build !linux

package runtime

func recoverFileResourceRecoveryTaskConsumerWALLockPlatformV1(
	path string,
	expected ResourceRecoveryTaskConsumerWALLockOwnerReportV1,
) (string, error) {
	return "", ErrResourceRecoveryTaskConsumerWALLockRecoveryUnsupportedV1
}
