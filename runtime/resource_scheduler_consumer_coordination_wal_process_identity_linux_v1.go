//go:build linux

package runtime

import (
 "encoding/hex"
 "fmt"
 "os"
 "strconv"
 "strings"
)

type resourceRecoveryTaskConsumerWALProcessIdentityV1 struct {
 PID int
 StartTicks uint64
 BootID string
 State byte
}

func readResourceRecoveryTaskConsumerWALProcessIdentityV1(pid int) (resourceRecoveryTaskConsumerWALProcessIdentityV1,error) {
 if pid<=0 { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("invalid process id %d",pid) }
 data,err:=os.ReadFile(fmt.Sprintf("/proc/%d/stat",pid))
 if err!=nil { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("read process stat for pid %d: %w",pid,err) }
 identity,err:=parseResourceRecoveryTaskConsumerWALProcessStatV1(pid,string(data))
 if err!=nil { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},err }
 boot,err:=os.ReadFile("/proc/sys/kernel/random/boot_id")
 if err!=nil { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("read Linux boot id: %w",err) }
 identity.BootID=strings.TrimSpace(string(boot))
 if !validResourceRecoveryTaskConsumerWALBootIDV1(identity.BootID) { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("invalid Linux boot id %q",identity.BootID) }
 return identity,nil
}

func validResourceRecoveryTaskConsumerWALBootIDV1(value string) bool {
 compact:=strings.ReplaceAll(value,"-","")
 if len(compact)!=32 { return false }
 decoded,err:=hex.DecodeString(compact)
 return err==nil && len(decoded)==16
}

func parseResourceRecoveryTaskConsumerWALProcessStatV1(pid int,stat string) (resourceRecoveryTaskConsumerWALProcessIdentityV1,error) {
 if pid<=0 { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("invalid process id %d",pid) }
 open:=strings.IndexByte(stat,'(')
 close:=strings.LastIndexByte(stat,')')
 if open<=0 || close<=open || close+1>=len(stat) { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("malformed proc stat command field") }
 prefix:=strings.Fields(stat[:open])
 if len(prefix)!=1 { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("malformed proc stat pid field") }
 actualPID,err:=strconv.Atoi(prefix[0])
 if err!=nil || actualPID!=pid { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("proc stat pid mismatch: requested %d, got %q",pid,prefix[0]) }
 fields:=strings.Fields(stat[close+1:])
 if len(fields)<=19 || len(fields[0])!=1 { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("proc stat lacks state or starttime fields") }
 state:=fields[0][0]
 if !strings.ContainsRune("RSDTtXZPI",rune(state)) { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("invalid proc stat state %q",state) }
 startTicks,err:=strconv.ParseUint(fields[19],10,64)
 if err!=nil { return resourceRecoveryTaskConsumerWALProcessIdentityV1{},fmt.Errorf("invalid proc stat starttime %q",fields[19]) }
 return resourceRecoveryTaskConsumerWALProcessIdentityV1{PID:pid,StartTicks:startTicks,State:state},nil
}
