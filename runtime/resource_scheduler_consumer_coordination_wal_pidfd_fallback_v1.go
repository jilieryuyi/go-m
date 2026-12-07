//go:build !linux || (linux && !amd64 && !arm64)

package runtime

import (
 "errors"
 "fmt"
)

var errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1 = errors.New("pidfd is unsupported on this platform")

func openResourceRecoveryTaskConsumerWALPIDFDV1(pid int) (int,error) {
 if pid<=0 { return -1,fmt.Errorf("invalid process id %d",pid) }
 return -1,errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1
}
func resourceRecoveryTaskConsumerWALPIDFDExitedV1(fd int) (bool,error) {
 return false,errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1
}
func closeResourceRecoveryTaskConsumerWALPIDFDV1(fd int) error { return nil }

func classifyResourceRecoveryTaskConsumerWALProcessIdentityWithPIDFDV1(pid int,startTicks uint64,bootID string) string {
 return resourceRecoveryTaskConsumerWALProcessStatusUnknownV1
}
