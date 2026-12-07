//go:build linux && (amd64 || arm64)

package runtime

import (
 "errors"
 "os"
 "os/exec"
 "testing"
 "time"
)

func TestWALPIDFDV1TracksCurrentProcess(t *testing.T) {
 fd,err:=openResourceRecoveryTaskConsumerWALPIDFDV1(os.Getpid())
 if errors.Is(err,errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1) { t.Skipf("pidfd unavailable: %v",err) }
 if err!=nil { t.Fatal(err) }
 defer closeResourceRecoveryTaskConsumerWALPIDFDV1(fd)
 exited,err:=resourceRecoveryTaskConsumerWALPIDFDExitedV1(fd)
 if err!=nil { t.Fatal(err) }
 if exited { t.Fatal("current process pidfd reported exited") }
}

func TestWALPIDFDV1TracksChildExit(t *testing.T) {
 command:=exec.Command("sh","-c","sleep 30")
 if err:=command.Start(); err!=nil { t.Skipf("start helper process: %v",err) }
 fd,err:=openResourceRecoveryTaskConsumerWALPIDFDV1(command.Process.Pid)
 if errors.Is(err,errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1) {
  _=command.Process.Kill(); _=command.Wait()
  t.Skipf("pidfd unavailable: %v",err)
 }
 if err!=nil { _=command.Process.Kill(); _=command.Wait(); t.Fatal(err) }
 defer closeResourceRecoveryTaskConsumerWALPIDFDV1(fd)
 exited,err:=resourceRecoveryTaskConsumerWALPIDFDExitedV1(fd)
 if err!=nil { t.Fatal(err) }
 if exited { t.Fatal("running child pidfd reported exited") }
 if err:=command.Process.Kill(); err!=nil { t.Fatal(err) }
 if err:=command.Wait(); err!=nil {
  var exitErr *exec.ExitError
  if !errors.As(err,&exitErr) { t.Fatal(err) }
 }
 deadline:=time.Now().Add(2*time.Second)
 for {
  exited,checkErr:=resourceRecoveryTaskConsumerWALPIDFDExitedV1(fd)
  if checkErr!=nil { t.Fatal(checkErr) }
  if exited { break }
  if time.Now().After(deadline) { t.Fatal("pidfd did not report child exit before deadline") }
  time.Sleep(time.Millisecond)
 }
}

func TestWALPIDFDV1RejectsInvalidPID(t *testing.T) {
 if _,err:=openResourceRecoveryTaskConsumerWALPIDFDV1(0);err==nil { t.Fatal("expected invalid PID error") }
}

func TestWALPIDFDV1ClassifiesLiveProcess(t *testing.T) {
 identity,err:=readResourceRecoveryTaskConsumerWALProcessIdentityV1(os.Getpid())
 if err!=nil { t.Fatal(err) }
 got:=classifyResourceRecoveryTaskConsumerWALProcessIdentityV1(identity.PID,identity.StartTicks,identity.BootID)
 if got!=resourceRecoveryTaskConsumerWALProcessStatusRunningV1 {
  t.Fatalf("current process status=%q, want running",got)
 }
}

func TestWALPIDFDV1ClassifiesExitedProcess(t *testing.T) {
 command:=exec.Command("sh","-c","sleep 30")
 if err:=command.Start();err!=nil { t.Skipf("start helper process: %v",err) }
 identity,err:=readResourceRecoveryTaskConsumerWALProcessIdentityV1(command.Process.Pid)
 if err!=nil { _=command.Process.Kill(); _=command.Wait(); t.Fatal(err) }
 fd,err:=openResourceRecoveryTaskConsumerWALPIDFDV1(command.Process.Pid)
 if errors.Is(err,errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1) {
  _=command.Process.Kill(); _=command.Wait(); t.Skipf("pidfd unavailable: %v",err)
 }
 if err!=nil { _=command.Process.Kill(); _=command.Wait(); t.Fatal(err) }
 defer closeResourceRecoveryTaskConsumerWALPIDFDV1(fd)
 if err:=command.Process.Kill();err!=nil { t.Fatal(err) }
 if err:=command.Wait();err!=nil {
  var exitErr *exec.ExitError
  if !errors.As(err,&exitErr) { t.Fatal(err) }
 }
 got:=classifyResourceRecoveryTaskConsumerWALProcessIdentityV1(identity.PID,identity.StartTicks,identity.BootID)
 if got!=resourceRecoveryTaskConsumerWALProcessStatusExitedV1 {
  t.Fatalf("exited process status=%q, want exited",got)
 }
}
