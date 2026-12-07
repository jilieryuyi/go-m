//go:build !linux

package runtime

// Non-Linux writers retain O_EXCL lock-file coordination. Mutating lock
// recovery remains unsupported until a crash-released cross-process gate is
// implemented for the target platform.
func acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(directory string) (func() error, error) {
	return func() error { return nil }, nil
}
