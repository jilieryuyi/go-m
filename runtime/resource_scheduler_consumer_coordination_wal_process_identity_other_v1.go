//go:build !linux

package runtime

import (
	"fmt"
)


type resourceRecoveryTaskConsumerWALProcessIdentityV1 struct {
	PID        int
	StartTicks uint64
	BootID string
	State      byte
}

func readResourceRecoveryTaskConsumerWALProcessIdentityV1(pid int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
	if pid <= 0 {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, fmt.Errorf("invalid process id %d", pid)
	}
	return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessIdentityUnsupportedV1
}
