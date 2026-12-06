//go:build !linux

package runtime

import (
	"errors"
	"fmt"
)

var errResourceRecoveryTaskConsumerWALProcessIdentityUnsupportedV1 = errors.New("process-instance identity is unsupported on this platform")

type resourceRecoveryTaskConsumerWALProcessIdentityV1 struct {
	PID        int
	StartTicks uint64
	State      byte
}

func readResourceRecoveryTaskConsumerWALProcessIdentityV1(pid int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
	if pid <= 0 {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, fmt.Errorf("invalid process id %d", pid)
	}
	return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessIdentityUnsupportedV1
}
