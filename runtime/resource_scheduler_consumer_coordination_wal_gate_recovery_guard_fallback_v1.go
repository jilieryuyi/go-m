//go:build !linux

package runtime

import (
	"errors"
	"fmt"
)

var errResourceRecoveryTaskConsumerWALGateRecoveryGuardUnsupportedV1 = errors.New("WAL reader gate recovery guard is unsupported on this platform")

func acquireResourceRecoveryTaskConsumerWALGateRecoveryGuardV1(directory string) (func() error, error) {
	return nil, fmt.Errorf("%w", errResourceRecoveryTaskConsumerWALGateRecoveryGuardUnsupportedV1)
}
