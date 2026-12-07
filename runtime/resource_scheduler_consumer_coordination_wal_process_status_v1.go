package runtime

import (
 "encoding/hex"
	"errors"
 "strings"
)

var errResourceRecoveryTaskConsumerWALProcessNotFoundV1 = errors.New("WAL lock owner process not found")

const (
 resourceRecoveryTaskConsumerWALProcessStatusUnknownV1 = "unknown"
 resourceRecoveryTaskConsumerWALProcessStatusRunningV1 = "running"
 resourceRecoveryTaskConsumerWALProcessStatusExitedV1 = "exited"
 resourceRecoveryTaskConsumerWALProcessStatusPIDReusedV1 = "pid-reused"
 resourceRecoveryTaskConsumerWALProcessStatusBootChangedV1 = "boot-changed"
)

func validResourceRecoveryTaskConsumerWALBootIDV1(value string) bool {
 if len(value)!=36 || value[8]!='-' || value[13]!='-' || value[18]!='-' || value[23]!='-' { return false }
 compact:=strings.ReplaceAll(value,"-","")
 decoded,err:=hex.DecodeString(compact)
 return err==nil && len(decoded)==16
}

func classifyResourceRecoveryTaskConsumerWALProcessIdentityV1(pid int,startTicks uint64,bootID string) string {
 return classifyResourceRecoveryTaskConsumerWALProcessIdentityWithPIDFDV1(pid,startTicks,bootID)
}

func classifyObservedResourceRecoveryTaskConsumerWALProcessIdentityV1(pid int,startTicks uint64,bootID string,observed resourceRecoveryTaskConsumerWALProcessIdentityV1,err error) string {
 if pid<=0 || bootID=="" || err!=nil || observed.PID!=pid || observed.BootID=="" {
  return resourceRecoveryTaskConsumerWALProcessStatusUnknownV1
 }
 if observed.BootID!=bootID { return resourceRecoveryTaskConsumerWALProcessStatusBootChangedV1 }
 if observed.StartTicks!=startTicks { return resourceRecoveryTaskConsumerWALProcessStatusPIDReusedV1 }
 if observed.State=='Z' || observed.State=='X' { return resourceRecoveryTaskConsumerWALProcessStatusExitedV1 }
 return resourceRecoveryTaskConsumerWALProcessStatusRunningV1
}
