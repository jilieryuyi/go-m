//go:build linux && (amd64 || arm64)

package runtime

import (
 "errors"
 "fmt"
 "runtime"
 "syscall"
 "time"
 "unsafe"
)

var errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1 = errors.New("Linux pidfd is unsupported by this kernel or platform")

const (
 resourceRecoveryTaskConsumerWALPIDFDOpenSyscallV1 = 434
 resourceRecoveryTaskConsumerWALPollSyscallV1 = 7
 resourceRecoveryTaskConsumerWALPollInV1 = 0x001
 resourceRecoveryTaskConsumerWALPollErrV1 = 0x008
 resourceRecoveryTaskConsumerWALPollHupV1 = 0x010
 resourceRecoveryTaskConsumerWALPollNvalV1 = 0x020
)

type resourceRecoveryTaskConsumerWALPollFDV1 struct {
 FD int32
 Events int16
 Revents int16
}

// openResourceRecoveryTaskConsumerWALPIDFDV1 binds a descriptor to the
// process instance currently referenced by pid. The descriptor remains bound
// even if the numeric PID is later reused.
func openResourceRecoveryTaskConsumerWALPIDFDV1(pid int) (int,error) {
 if pid<=0 { return -1,fmt.Errorf("invalid process id %d",pid) }
 fd,_,errno:=syscall.Syscall(resourceRecoveryTaskConsumerWALPIDFDOpenSyscallV1,uintptr(pid),0,0)
 if errno!=0 {
  if errno==syscall.ENOSYS || errno==syscall.EINVAL || errno==syscall.EOPNOTSUPP {
   return -1,fmt.Errorf("%w: %v",errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1,errno)
  }
  return -1,fmt.Errorf("pidfd_open for pid %d: %w",pid,errno)
 }
 return int(fd),nil
}

// resourceRecoveryTaskConsumerWALPIDFDExitedV1 reports whether the process
// referenced by fd has exited. A zero-timeout poll keeps this check bounded.
func resourceRecoveryTaskConsumerWALPIDFDExitedV1(fd int) (bool,error) {
 if fd<0 { return false,fmt.Errorf("invalid pidfd %d",fd) }
 pfd:=resourceRecoveryTaskConsumerWALPollFDV1{FD:int32(fd),Events:resourceRecoveryTaskConsumerWALPollInV1}
 for {
  _,_,errno:=syscall.Syscall(resourceRecoveryTaskConsumerWALPollSyscallV1,uintptr(unsafe.Pointer(&pfd)),1,0)
  runtime.KeepAlive(&pfd)
  if errno==syscall.EINTR { continue }
  if errno!=0 { return false,fmt.Errorf("poll pidfd %d: %w",fd,errno) }
  mask:=resourceRecoveryTaskConsumerWALPollInV1|resourceRecoveryTaskConsumerWALPollErrV1|resourceRecoveryTaskConsumerWALPollHupV1|resourceRecoveryTaskConsumerWALPollNvalV1
  return pfd.Revents&mask!=0,nil
 }
}

func closeResourceRecoveryTaskConsumerWALPIDFDV1(fd int) error {
 if fd<0 { return nil }
 if err:=syscall.Close(fd);err!=nil { return fmt.Errorf("close pidfd %d: %w",fd,err) }
 return nil
}

// waitResourceRecoveryTaskConsumerWALPIDFDExitV1 is intentionally test-only
// infrastructure kept private to this package.
func waitResourceRecoveryTaskConsumerWALPIDFDExitV1(fd int,deadline time.Time) error {
 for {
  exited,err:=resourceRecoveryTaskConsumerWALPIDFDExitedV1(fd)
  if err!=nil { return err }
  if exited { return nil }
  if time.Now().After(deadline) { return fmt.Errorf("timed out waiting for pidfd exit") }
  time.Sleep(time.Millisecond)
 }
}
