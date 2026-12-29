//go:build linux && (amd64 || arm64)

package runtime

import (
 "errors"
 "os"
 "os/exec"
 "path/filepath"
 "strconv"
 "strings"
 "sync"
 "testing"
 "time"
)

func TestWALReaderLeaseReapV1SubprocessHelper(t *testing.T) {
 if os.Getenv("GO_WAL_GUARD_HELPER")=="1" {
  dir:=os.Getenv("GO_WAL_GATE_DIR")
  ready:=os.Getenv("GO_WAL_GATE_READY")
  release:=os.Getenv("GO_WAL_GATE_RELEASE")
  if dir=="" || ready=="" || release=="" { os.Exit(91) }
  unlock,err:=acquireResourceRecoveryTaskConsumerWALGateRecoveryGuardV1(dir)
  if err!=nil { os.Exit(92) }
  if err:=os.WriteFile(ready,[]byte("ready"),0600);err!=nil { _=unlock(); os.Exit(93) }
  for {
   if _,err:=os.Stat(release);err==nil { break } else if !errors.Is(err,os.ErrNotExist) { _=unlock(); os.Exit(94) }
   time.Sleep(5*time.Millisecond)
  }
  if err:=unlock();err!=nil { os.Exit(95) }
  return
 }
 if os.Getenv("GO_WAL_GATE_CRASH_HELPER")=="1" {
  dir:=os.Getenv("GO_WAL_GATE_DIR")
  if dir=="" { os.Exit(89) }
  if _,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);err!=nil { os.Exit(90) }
  os.Exit(0) // Simulate process death without releasing the gate.
 }
 if os.Getenv("GO_WAL_GATE_HELPER")=="1" {
  dir:=os.Getenv("GO_WAL_GATE_DIR")
  ready:=os.Getenv("GO_WAL_GATE_READY")
  release:=os.Getenv("GO_WAL_GATE_RELEASE")
  if dir=="" || ready=="" || release=="" { os.Exit(84) }
  gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
  if err!=nil { os.Exit(85) }
  if err:=os.WriteFile(ready,[]byte("ready"),0600);err!=nil { _=gate.Release(); os.Exit(86) }
  for {
   if _,err:=os.Stat(release);err==nil { break } else if !errors.Is(err,os.ErrNotExist) { _=gate.Release(); os.Exit(87) }
   time.Sleep(5*time.Millisecond)
  }
  if err:=gate.Release();err!=nil { os.Exit(88) }
  return
 }
 if os.Getenv("GO_WAL_REAP_HELPER")!="1" { return }
 dir:=os.Getenv("GO_WAL_REAP_DIR")
 ready:=os.Getenv("GO_WAL_REAP_READY")
 if dir=="" || ready=="" { os.Exit(81) }
 if _,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir);err!=nil { os.Exit(82) }
 if err:=os.WriteFile(ready,[]byte("ready"),0600);err!=nil { os.Exit(83) }
 for { time.Sleep(time.Hour) }
}

func TestReapExitedWALReaderLeaseV1(t *testing.T) {
 requireWALPIDFDSupportV1(t)
 dir:=t.TempDir()
 ready:=filepath.Join(dir,"reader.ready")
 command:=exec.Command(os.Args[0],"-test.run=^TestWALReaderLeaseReapV1SubprocessHelper$")
 command.Env=append(os.Environ(),"GO_WAL_REAP_HELPER=1","GO_WAL_REAP_DIR="+dir,"GO_WAL_REAP_READY="+ready)
 if err:=command.Start();err!=nil { t.Fatal(err) }
 deadline:=time.Now().Add(5*time.Second)
 for {
  if _,err:=os.Stat(ready);err==nil { break } else if !errors.Is(err,os.ErrNotExist) { _=command.Process.Kill(); _=command.Wait(); t.Fatal(err) }
  if time.Now().After(deadline) { _=command.Process.Kill(); _=command.Wait(); t.Fatal("reader helper did not become ready") }
  time.Sleep(5*time.Millisecond)
 }
 // Terminate the helper without releasing its lease to model a process crash.
 if err:=command.Process.Kill();err!=nil { t.Fatalf("kill reader helper: %v",err) }
 if err:=command.Wait();err==nil { t.Fatal("reader helper unexpectedly exited cleanly before crash simulation") }
 report,err:=ReapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesV1(dir)
 if err!=nil { t.Fatal(err) }
 if report.Removed!=1 || report.Skipped!=0 { t.Fatalf("unexpected reap report: %+v",report) }
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil { t.Fatal(err) }
 count,countErr:=gate.ReaderCount()
 releaseErr:=gate.Release()
 if countErr!=nil { t.Fatal(countErr) }
 if releaseErr!=nil { t.Fatal(releaseErr) }
 if count!=0 { t.Fatalf("reader count after reap=%d, want 0",count) }
}

func TestReapWALReaderLeasesV1KeepsLiveAndLegacyEntries(t *testing.T) {
 requireWALPIDFDSupportV1(t)
 dir:=t.TempDir()
 live,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
 if err!=nil { t.Fatal(err) }
 defer live.Release()
 readerDir:=filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderDirectoryV1)
 legacy:=filepath.Join(readerDir,"reader-legacy.lease")
 metadata:="pid=424242\ncreated_at="+time.Now().UTC().Format(time.RFC3339Nano)+"\n"
 if err:=os.WriteFile(legacy,[]byte(metadata),0600);err!=nil { t.Fatal(err) }
 report,err:=ReapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesV1(dir)
 if err!=nil { t.Fatal(err) }
 if report.Removed!=0 || report.Retained!=1 || report.Skipped!=1 {
  t.Fatalf("unexpected conservative reap report: %+v",report)
 }
 if _,err:=os.Stat(legacy);err!=nil { t.Fatalf("legacy lease was removed: %v",err) }
 if _,err:=os.Stat(live.path);err!=nil { t.Fatalf("live lease was removed: %v",err) }
}

func TestReapWALReaderLeasesV1LeavesSymlinkAndMalformedEntries(t *testing.T) {
 dir:=t.TempDir()
 readerDir:=filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderDirectoryV1)
 if err:=os.MkdirAll(readerDir,0700);err!=nil { t.Fatal(err) }
 target:=filepath.Join(dir,"target")
 if err:=os.WriteFile(target,[]byte("pid=1\ncreated_at=bad\n"),0600);err!=nil { t.Fatal(err) }
 link:=filepath.Join(readerDir,"reader-link.lease")
 if err:=os.Symlink(target,link);err!=nil { t.Skipf("symlink unavailable: %v",err) }
 malformed:=filepath.Join(readerDir,"reader-malformed.lease")
 if err:=os.WriteFile(malformed,[]byte("not metadata"),0600);err!=nil { t.Fatal(err) }
 report,err:=ReapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesV1(dir)
 if err!=nil { t.Fatal(err) }
 if report.Removed!=0 || report.Skipped!=2 { t.Fatalf("unexpected reap report: %+v",report) }
 if _,err:=os.Lstat(link);err!=nil { t.Fatalf("symlink was removed: %v",err) }
 if _,err:=os.Stat(malformed);err!=nil { t.Fatalf("malformed lease was removed: %v",err) }
}

func requireWALPIDFDSupportV1(t *testing.T) {
 t.Helper()
 fd,err:=openResourceRecoveryTaskConsumerWALPIDFDV1(os.Getpid())
 if errors.Is(err,errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1) { t.Skipf("pidfd unavailable: %v",err) }
 if err!=nil { t.Fatal(err) }
 if err:=closeResourceRecoveryTaskConsumerWALPIDFDV1(fd);err!=nil { t.Fatal(err) }
}

func TestReapWALReaderLeaseV1RemovesPIDReusedIdentity(t *testing.T) {
 requireWALPIDFDSupportV1(t)
 dir:=t.TempDir()
 identity,err:=readResourceRecoveryTaskConsumerWALProcessIdentityV1(os.Getpid())
 if err!=nil { t.Fatal(err) }
 if identity.StartTicks==^uint64(0) { t.Skip("cannot construct a distinct start tick") }
 readerDir:=filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderDirectoryV1)
 if err:=os.MkdirAll(readerDir,0700);err!=nil { t.Fatal(err) }
 path:=filepath.Join(readerDir,"reader-reused.lease")
 metadata:="pid="+strconv.Itoa(identity.PID)+"\ncreated_at="+time.Now().UTC().Format(time.RFC3339Nano)+"\nprocess_start_ticks="+strconv.FormatUint(identity.StartTicks+1,10)+"\nprocess_boot_id="+identity.BootID+"\n"
 if err:=os.WriteFile(path,[]byte(metadata),0600);err!=nil { t.Fatal(err) }
 report,err:=ReapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesV1(dir)
 if err!=nil { t.Fatal(err) }
 if report.Removed!=1 || len(report.Entries)!=1 || report.Entries[0].ProcessStatus!=resourceRecoveryTaskConsumerWALProcessStatusPIDReusedV1 {
  t.Fatalf("PID-reuse lease was not safely reaped: %+v",report)
 }
 if _,err:=os.Stat(path);!errors.Is(err,os.ErrNotExist) { t.Fatalf("stale PID-reuse lease remains: %v",err) }
}

func TestReapWALReaderLeaseV1RetriesDirectorySyncAfterUnlink(t *testing.T) {
 requireWALPIDFDSupportV1(t)
 dir:=t.TempDir()
 identity,err:=readResourceRecoveryTaskConsumerWALProcessIdentityV1(os.Getpid())
 if err!=nil { t.Fatal(err) }
 readerDir:=filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderDirectoryV1)
 if err:=os.MkdirAll(readerDir,0700);err!=nil { t.Fatal(err) }
 path:=filepath.Join(readerDir,"reader-exited.lease")
 metadata:="pid=2147483647\ncreated_at="+time.Now().UTC().Format(time.RFC3339Nano)+"\nprocess_start_ticks=1\nprocess_boot_id="+identity.BootID+"\n"
 if err:=os.WriteFile(path,[]byte(metadata),0600);err!=nil { t.Fatal(err) }
 syncCalls:=0
 syncFailure:=errors.New("injected directory sync failure")
 first,firstErr:=reapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesWithSyncV1(dir,func(string)error {
  syncCalls++
  return syncFailure
 })
 if !errors.Is(firstErr,syncFailure) { t.Fatalf("first reap error=%v, want injected sync failure",firstErr) }
 if first.Removed!=1 || first.DirectorySynced { t.Fatalf("unexpected first reap report: %+v",first) }
 if _,err:=os.Lstat(path);!errors.Is(err,os.ErrNotExist) { t.Fatalf("stale lease still exists after unlink: %v",err) }
 second,secondErr:=reapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesWithSyncV1(dir,func(string)error {
  syncCalls++
  return nil
 })
 if secondErr!=nil { t.Fatalf("retry directory sync: %v",secondErr) }
 if second.Removed!=0 || !second.DirectorySynced { t.Fatalf("unexpected retry report: %+v",second) }
 if syncCalls!=2 { t.Fatalf("directory sync calls=%d, want 2",syncCalls) }
}

func TestReapWALReaderLeaseV1ConcurrentReleaseIsIdempotent(t *testing.T) {
 requireWALPIDFDSupportV1(t)
 dir:=t.TempDir()
 identity,err:=readResourceRecoveryTaskConsumerWALProcessIdentityV1(os.Getpid())
 if err!=nil { t.Fatal(err) }
 readerDir:=filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderDirectoryV1)
 if err:=os.MkdirAll(readerDir,0700);err!=nil { t.Fatal(err) }
 path:=filepath.Join(readerDir,"reader-release-race.lease")
 metadata:="pid=2147483647\ncreated_at="+time.Now().UTC().Format(time.RFC3339Nano)+"\nprocess_start_ticks=1\nprocess_boot_id="+identity.BootID+"\n"
 if err:=os.WriteFile(path,[]byte(metadata),0600);err!=nil { t.Fatal(err) }
 report,err:=reapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesWithOpsV1(dir,syncResourceRecoveryTaskConsumerWALDirectoryV1,func(name string)error {
  // Model Release winning after the reaper's inode revalidation.
  if err:=os.Remove(name);err!=nil { return err }
  return os.ErrNotExist
 })
 if err!=nil { t.Fatalf("concurrent Release was reported as reap failure: %v",err) }
 if report.Removed!=0 || report.Skipped!=1 || !report.DirectorySynced {
  t.Fatalf("unexpected idempotent race report: %+v",report)
 }
 if report.Entries[0].RemovalIssue!="lease was already removed before unlink" {
  t.Fatalf("missing concurrent removal diagnostic: %+v",report.Entries[0])
 }
 if _,err:=os.Lstat(path);!errors.Is(err,os.ErrNotExist) {
  t.Fatalf("lease remains after simulated concurrent Release: %v",err)
 }
}

func TestReapWALReaderLeasesV1ConcurrentProcessGateIsFailFast(t *testing.T) {
 dir:=t.TempDir()
 ready:=filepath.Join(dir,"gate.ready")
 release:=filepath.Join(dir,"gate.release")
 command:=exec.Command(os.Args[0],"-test.run=^TestWALReaderLeaseReapV1SubprocessHelper$")
 command.Env=append(os.Environ(),"GO_WAL_GATE_HELPER=1","GO_WAL_GATE_DIR="+dir,"GO_WAL_GATE_READY="+ready,"GO_WAL_GATE_RELEASE="+release)
 if err:=command.Start();err!=nil { t.Fatal(err) }
 defer func(){ _=command.Process.Kill(); _=command.Wait() }()
 deadline:=time.Now().Add(5*time.Second)
 for {
  if _,err:=os.Stat(ready);err==nil { break } else if !errors.Is(err,os.ErrNotExist) { t.Fatal(err) }
  if time.Now().After(deadline) { t.Fatal("gate helper did not become ready") }
  time.Sleep(5*time.Millisecond)
 }
 if _,err:=ReapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesV1(dir);!errors.Is(err,os.ErrExist) {
  t.Fatalf("reaper should fail fast while another process owns Reader Gate: %v",err)
 }
 if err:=os.WriteFile(release,[]byte("release"),0600);err!=nil { t.Fatal(err) }
 if err:=command.Wait();err!=nil { t.Fatalf("gate helper failed: %v",err) }
 report,err:=ReapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesV1(dir)
 if err!=nil { t.Fatalf("reaper did not recover after gate owner exited: %v",err) }
 if !report.DirectorySynced { t.Fatalf("retry did not sync reader directory: %+v",report) }
}

func TestRecoverWALReaderGateV1RemovesOnlyProvenStaleOwner(t *testing.T) {
 requireWALPIDFDSupportV1(t)
 dir:=t.TempDir()
 command:=exec.Command(os.Args[0],"-test.run=^TestWALReaderLeaseReapV1SubprocessHelper$")
 command.Env=append(os.Environ(),"GO_WAL_GATE_CRASH_HELPER=1","GO_WAL_GATE_DIR="+dir)
 if err:=command.Run();err!=nil { t.Fatalf("crash helper: %v",err) }
 gatePath:=filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderGateV1)
 if _,err:=os.Lstat(gatePath);err!=nil { t.Fatalf("crashed process did not leave gate: %v",err) }
 recovered,err:=RecoverFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil { t.Fatalf("recover stale gate: %v",err) }
 if !recovered { t.Fatal("stale gate was not recovered") }
 if _,err:=os.Lstat(gatePath);!errors.Is(err,os.ErrNotExist) { t.Fatalf("stale gate still exists: %v",err) }
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil { t.Fatalf("gate unavailable after recovery: %v",err) }
 if err:=gate.Release();err!=nil { t.Fatal(err) }
}

func TestRecoverWALReaderGateV1RetainsLiveAndLegacyOwners(t *testing.T) {
 requireWALPIDFDSupportV1(t)
 dir:=t.TempDir()
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil { t.Fatal(err) }
 recovered,err:=RecoverFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil { t.Fatalf("inspect live gate: %v",err) }
 if recovered { t.Fatal("live gate was incorrectly recovered") }
 if err:=gate.Release();err!=nil { t.Fatal(err) }

 gatePath:=filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderGateV1)
 if err:=os.WriteFile(gatePath,[]byte("pid=12345\n"),0600);err!=nil { t.Fatal(err) }
 recovered,err=RecoverFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil { t.Fatalf("inspect legacy gate: %v",err) }
 if recovered { t.Fatal("legacy PID-only gate was incorrectly recovered") }
 if _,err:=os.Lstat(gatePath);err!=nil { t.Fatalf("legacy gate was removed: %v",err) }
}

func TestRecoverWALReaderGateV1SerializesConcurrentRecoverers(t *testing.T) {
 requireWALPIDFDSupportV1(t)
 dir:=t.TempDir()
 identity,err:=readResourceRecoveryTaskConsumerWALProcessIdentityV1(os.Getpid())
 if err!=nil { t.Fatal(err) }
 gatePath:=filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderGateV1)
 stale:="pid="+strconv.Itoa(os.Getpid())+"\nprocess_start_ticks=1\nprocess_boot_id="+identity.BootID+"\n"
 if err:=os.WriteFile(gatePath,[]byte(stale),0600);err!=nil { t.Fatal(err) }
 var wg sync.WaitGroup
 results:=make(chan bool,2)
 errs:=make(chan error,2)
 for i:=0;i<2;i++ {
  wg.Add(1)
  go func(){
   defer wg.Done()
   for {
    recovered,err:=RecoverFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
    if errors.Is(err,os.ErrExist) { time.Sleep(time.Millisecond); continue }
    results<-recovered
    errs<-err
    return
   }
  }()
 }
 wg.Wait();close(results);close(errs)
 recoveredCount:=0
 for recovered:=range results { if recovered { recoveredCount++ } }
 for err:=range errs { if err!=nil { t.Fatalf("concurrent recovery: %v",err) } }
 if recoveredCount!=1 { t.Fatalf("successful recoveries=%d, want exactly one",recoveredCount) }
}

func TestRecoverWALReaderGateV1CrossProcessRecoveryGuardContention(t *testing.T) {
 requireWALPIDFDSupportV1(t)
 dir:=t.TempDir()
 identity,err:=readResourceRecoveryTaskConsumerWALProcessIdentityV1(os.Getpid())
 if err!=nil { t.Fatal(err) }
 stale:="pid="+strconv.Itoa(os.Getpid())+"\nprocess_start_ticks=1\nprocess_boot_id="+identity.BootID+"\n"
 if err:=os.WriteFile(filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderGateV1),[]byte(stale),0600);err!=nil { t.Fatal(err) }
 ready:=filepath.Join(dir,"guard.ready")
 release:=filepath.Join(dir,"guard.release")
 command:=exec.Command(os.Args[0],"-test.run=^TestWALReaderLeaseReapV1SubprocessHelper$")
 command.Env=append(os.Environ(),"GO_WAL_GUARD_HELPER=1","GO_WAL_GATE_DIR="+dir,"GO_WAL_GATE_READY="+ready,"GO_WAL_GATE_RELEASE="+release)
 if err:=command.Start();err!=nil { t.Fatal(err) }
 defer func(){ _=command.Process.Kill(); _=command.Wait() }()
 deadline:=time.Now().Add(5*time.Second)
 for {
  if _,err:=os.Stat(ready);err==nil { break } else if !errors.Is(err,os.ErrNotExist) { t.Fatal(err) }
  if time.Now().After(deadline) { t.Fatal("recovery guard helper did not become ready") }
  time.Sleep(5*time.Millisecond)
 }
 if _,err:=RecoverFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);!errors.Is(err,os.ErrExist) {
  t.Fatalf("recovery should fail fast while another process owns guard: %v",err)
 }
 if err:=os.WriteFile(release,[]byte("release"),0600);err!=nil { t.Fatal(err) }
 if err:=command.Wait();err!=nil { t.Fatalf("guard helper failed: %v",err) }
 recovered,err:=RecoverFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil { t.Fatalf("recover after guard release: %v",err) }
 if !recovered { t.Fatal("stale gate not recovered after guard release") }
}


func TestRecoverWALReaderGateV1RetriesDirectorySyncAfterUnlink(t *testing.T) {
 requireWALPIDFDSupportV1(t)
 dir:=t.TempDir()
 identity,err:=readResourceRecoveryTaskConsumerWALProcessIdentityV1(os.Getpid())
 if err!=nil { t.Fatal(err) }
 if identity.StartTicks==^uint64(0) { t.Skip("cannot construct a distinct process start tick") }
 gatePath:=filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderGateV1)
 metadata:="pid="+strconv.Itoa(identity.PID)+"\nprocess_start_ticks="+strconv.FormatUint(identity.StartTicks+1,10)+"\nprocess_boot_id="+identity.BootID+"\n"
 if err:=os.WriteFile(gatePath,[]byte(metadata),0600);err!=nil { t.Fatal(err) }

 syncFailure:=errors.New("injected WAL gate directory sync failure")
 syncCalls:=0
 recovered,firstErr:=recoverFileResourceRecoveryTaskConsumerWALReaderGateWithSyncV1(dir,func(string)error {
  syncCalls++
  return syncFailure
 })
 if !recovered || !errors.Is(firstErr,syncFailure) {
  t.Fatalf("first recovery=(%v,%v), want removed gate plus sync failure",recovered,firstErr)
 }
 if _,err:=os.Lstat(gatePath);!errors.Is(err,os.ErrNotExist) {
  t.Fatalf("stale gate remains after unlink: %v",err)
 }

 recovered,secondErr:=recoverFileResourceRecoveryTaskConsumerWALReaderGateWithSyncV1(dir,func(string)error {
  syncCalls++
  return nil
 })
 if recovered || secondErr!=nil {
  t.Fatalf("sync retry=(%v,%v), want absent gate and successful sync",recovered,secondErr)
 }
 if syncCalls!=2 { t.Fatalf("directory sync calls=%d, want 2",syncCalls) }
}



func TestWALReaderLeaseReapQuarantinePreservesReplacementV1(t *testing.T) {
 root:=t.TempDir()
 readerDir:=filepath.Join(root,resourceRecoveryTaskConsumerWALReaderDirectoryV1)
 if err:=os.MkdirAll(readerDir,0700);err!=nil{t.Fatal(err)}
 path:=filepath.Join(readerDir,"reader-stale.lease")
 replacementPath:=filepath.Join(root,"replacement.lease")
 if err:=os.WriteFile(path,[]byte("stale lease"),0600);err!=nil{t.Fatal(err)}
 replacement:=[]byte("replacement lease must survive")
 if err:=os.WriteFile(replacementPath,replacement,0600);err!=nil{t.Fatal(err)}
 expected,err:=os.Lstat(path);if err!=nil{t.Fatal(err)}
 rename:=func(oldPath,newPath string)error{
  if err:=os.Remove(oldPath);err!=nil{return err}
  if err:=os.Rename(replacementPath,oldPath);err!=nil{return err}
  return os.Rename(oldPath,newPath)
 }
 removed,err:=quarantineAndRemoveVerifiedWALReaderLeaseV1(path,expected,rename,os.Remove)
 if err==nil||!strings.Contains(err.Error(),"unexpected entry preserved"){
  t.Fatalf("quarantine result removed=%v err=%v, want replacement preservation",removed,err)
 }
 matches,err:=filepath.Glob(filepath.Join(root,".wal-reader-lease-reap-*","reader-stale.lease"))
 if err!=nil||len(matches)!=1{t.Fatalf("quarantined replacement not found: %v err=%v",matches,err)}
 got,err:=os.ReadFile(matches[0])
 if err!=nil||string(got)!=string(replacement){t.Fatalf("replacement data lost: %q err=%v",got,err)}
}
