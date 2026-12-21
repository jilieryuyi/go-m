package runtime

import (
 "errors"
 "fmt"
 "io"
 "os"
 "path/filepath"
 "strings"
)

type ResourceRecoveryTaskConsumerWALReaderLeaseReapReportV1 struct {
 Directory string
 Inspected int
 Removed int
 DirectorySynced bool
 Retained int
 Skipped int
 Entries []ResourceRecoveryTaskConsumerWALReaderLeaseDiagnosticV1
}

// ReapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesV1 removes only
// lease files whose recorded process instance is proven to have exited or
// been replaced. Unknown and legacy identities remain counted and untouched.
func ReapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesV1(directory string) (ResourceRecoveryTaskConsumerWALReaderLeaseReapReportV1,error) {
 return reapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesWithOpsV1(directory,syncResourceRecoveryTaskConsumerWALDirectoryV1,os.Remove)
}

func reapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesWithSyncV1(directory string,syncDirectory func(string)error) (ResourceRecoveryTaskConsumerWALReaderLeaseReapReportV1,error) {
 return reapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesWithOpsV1(directory,syncDirectory,os.Remove)
}

func reapExitedFileResourceRecoveryTaskConsumerWALReaderLeasesWithOpsV1(directory string,syncDirectory func(string)error,removeFile func(string)error) (report ResourceRecoveryTaskConsumerWALReaderLeaseReapReportV1,retErr error) {
 if removeFile==nil { return report,fmt.Errorf("nil WAL reader lease remove function") }
 if syncDirectory==nil { return report,fmt.Errorf("nil WAL reader lease directory sync function") }
 if directory=="" { return report,fmt.Errorf("empty WAL reader lease reap directory") }
 absolute,err:=filepath.Abs(directory)
 if err!=nil { return report,fmt.Errorf("resolve WAL reader lease directory: %w",err) }
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(absolute)
 if err!=nil { return report,fmt.Errorf("acquire WAL reader gate for reap: %w",err) }
 defer func() {
  if releaseErr:=gate.Release();releaseErr!=nil { retErr=errors.Join(retErr,fmt.Errorf("release WAL reader gate after reap: %w",releaseErr)) }
 }()
 report.Directory=absolute
 readerDir:=filepath.Join(absolute,resourceRecoveryTaskConsumerWALReaderDirectoryV1)
 dirInfo,err:=os.Lstat(readerDir)
 if errors.Is(err,os.ErrNotExist) { return report,nil }
 if err!=nil { return report,fmt.Errorf("inspect WAL reader lease directory: %w",err) }
 if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink!=0 { return report,fmt.Errorf("WAL reader lease path is not a real directory") }
 entries,err:=os.ReadDir(readerDir)
 if err!=nil { return report,fmt.Errorf("read WAL reader lease directory: %w",err) }
 for _,entry:=range entries {
  d,removed,entryErr:=reapOneResourceRecoveryTaskConsumerWALReaderLeaseWithRemoveV1(readerDir,entry.Name(),removeFile)
  report.Inspected++
  if removed { report.Removed++
  } else if d.ProcessStatus==resourceRecoveryTaskConsumerWALProcessStatusRunningV1 { report.Retained++
  } else { report.Skipped++ }
  report.Entries=append(report.Entries,d)
  if entryErr!=nil { retErr=errors.Join(retErr,entryErr) }
 }
 // Always sync, including empty retries. This closes the crash window where
 // unlink succeeded but the prior directory fsync failed or the process died.
 if err:=syncDirectory(readerDir);err!=nil {
  retErr=errors.Join(retErr,fmt.Errorf("sync WAL reader lease directory after reap: %w",err))
 } else {
  report.DirectorySynced=true
 }
 return report,retErr
}


 // quarantineAndRemoveVerifiedWALReaderLeaseV1 detaches a stale lease from
 // the counted reader directory, verifies the moved inode, and only then
 // unlinks it. Unexpected replacement entries are preserved for recovery.
func quarantineAndRemoveVerifiedWALReaderLeaseV1(path string, expected os.FileInfo, renameFile func(string,string)error, removeFile func(string)error)(bool,error) {
 root:=filepath.Dir(filepath.Dir(path))
 quarantineDir,err:=os.MkdirTemp(root,".wal-reader-lease-reap-")
 if err!=nil{return false,fmt.Errorf("create lease quarantine: %w",err)}
 quarantinePath:=filepath.Join(quarantineDir,filepath.Base(path))
 if err:=renameFile(path,quarantinePath);err!=nil {
  _=os.Remove(quarantineDir)
  if errors.Is(err,os.ErrNotExist){return false,nil}
  return false,fmt.Errorf("move lease into quarantine: %w",err)
 }
 moved,err:=os.Lstat(quarantinePath)
 if err!=nil{return false,fmt.Errorf("stat quarantined lease (preserved at %q): %w",quarantinePath,err)}
 if !moved.Mode().IsRegular()||!os.SameFile(expected,moved) {
  return false,fmt.Errorf("lease path changed identity during quarantine; unexpected entry preserved at %q",quarantinePath)
 }
 if err:=removeFile(quarantinePath);err!=nil&&!errors.Is(err,os.ErrNotExist) {
  if _,statErr:=os.Lstat(path);errors.Is(statErr,os.ErrNotExist) {
   if restoreErr:=renameFile(quarantinePath,path);restoreErr==nil {
    _=os.Remove(quarantineDir)
    return false,fmt.Errorf("remove verified lease: %w",err)
   } else {
    return false,errors.Join(fmt.Errorf("remove verified lease (preserved at %q): %w",quarantinePath,err),fmt.Errorf("restore lease path: %w",restoreErr))
   }
  }
  return false,fmt.Errorf("remove verified lease (preserved at %q): %w",quarantinePath,err)
 }
 if err:=os.Remove(quarantineDir);err!=nil&&!errors.Is(err,os.ErrNotExist){return false,fmt.Errorf("remove empty lease quarantine %q: %w",quarantineDir,err)}
 return true,nil
}

func reapOneResourceRecoveryTaskConsumerWALReaderLeaseV1(readerDir,name string) (ResourceRecoveryTaskConsumerWALReaderLeaseDiagnosticV1,bool,error) {
 return reapOneResourceRecoveryTaskConsumerWALReaderLeaseWithRemoveV1(readerDir,name,os.Remove)
}

func reapOneResourceRecoveryTaskConsumerWALReaderLeaseWithRemoveV1(readerDir,name string,removeFile func(string)error) (d ResourceRecoveryTaskConsumerWALReaderLeaseDiagnosticV1,removed bool,retErr error) {
 d.Name=name
 if !strings.HasPrefix(name,"reader-") || !strings.HasSuffix(name,".lease") { d.MetadataIssue="entry name is not a reader lease"; return d,false,nil }
 path:=filepath.Join(readerDir,name)
 info,err:=os.Lstat(path)
 if err!=nil {
  if errors.Is(err,os.ErrNotExist) { d.RemovalIssue="lease disappeared before inspection"; return d,false,nil }
  d.MetadataIssue=fmt.Sprintf("lstat lease entry: %v",err)
  return d,false,fmt.Errorf("inspect WAL reader lease %q: %w",name,err)
 }
 d.RegularFile=info.Mode().IsRegular()
 d.Size=info.Size()
 d.ModifiedAt=info.ModTime()
 if !d.RegularFile { d.MetadataIssue="lease entry is not a regular file"; return d,false,nil }
 f,err:=os.Open(path)
 if err!=nil {
  d.MetadataIssue=fmt.Sprintf("open lease metadata: %v",err)
  return d,false,fmt.Errorf("open WAL reader lease %q: %w",name,err)
 }
 fileClosed := false
 defer func() { if !fileClosed { retErr=errors.Join(retErr,f.Close()) } }()
 opened,err:=f.Stat()
 if err!=nil {
  d.MetadataIssue=fmt.Sprintf("stat opened lease: %v",err)
  return d,false,fmt.Errorf("stat opened WAL reader lease %q: %w",name,err)
 }
 if !os.SameFile(info,opened) {
  d.MetadataIssue="lease entry changed while being opened"
  return d,false,nil
 }
 raw,err:=io.ReadAll(io.LimitReader(f,4097))
 if err!=nil {
  d.MetadataIssue=fmt.Sprintf("read lease metadata: %v",err)
  return d,false,fmt.Errorf("read WAL reader lease %q: %w",name,err)
 }
 if len(raw)>4096 {
  d.MetadataIssue="lease metadata exceeds 4096 bytes"
  return d,false,nil
 }
 pid,created,ticks,bootID,err:=parseResourceRecoveryTaskConsumerWALReaderLeaseMetadataV1(raw)
 if err!=nil {
  d.MetadataIssue=err.Error()
  return d,false,nil
 }
 d.MetadataValid=true
 d.OwnerPID=pid
 d.CreatedAt=created
 d.ProcessStartTicks=ticks
 d.ProcessBootID=bootID
 d.ProcessIdentityAvailable=bootID!=""
 d.ProcessStatus=classifyResourceRecoveryTaskConsumerWALProcessIdentityV1(pid,ticks,bootID)
 if d.ProcessStatus!=resourceRecoveryTaskConsumerWALProcessStatusExitedV1 &&
  d.ProcessStatus!=resourceRecoveryTaskConsumerWALProcessStatusPIDReusedV1 &&
  d.ProcessStatus!=resourceRecoveryTaskConsumerWALProcessStatusBootChangedV1 {
  return d,false,nil
 }
 if err := f.Close(); err != nil {
  fileClosed = true
  d.RemovalIssue = fmt.Sprintf("close lease before quarantine: %v", err)
  return d,false,fmt.Errorf("close stale WAL reader lease %q before quarantine: %w",name,err)
 }
 fileClosed = true
 current,err:=os.Lstat(path)
 if errors.Is(err,os.ErrNotExist) {
  d.RemovalIssue="lease disappeared before unlink"
  return d,false,nil
 }
 if err!=nil {
  d.RemovalIssue=fmt.Sprintf("revalidate lease before unlink: %v",err)
  return d,false,fmt.Errorf("revalidate WAL reader lease %q: %w",name,err)
 }
 if !os.SameFile(opened,current) {
  d.RemovalIssue="lease inode changed before quarantine"
  return d,false,nil
 }
 removed,quarantineErr:=quarantineAndRemoveVerifiedWALReaderLeaseV1(path,opened,os.Rename,removeFile)
 if quarantineErr!=nil {
  d.RemovalIssue=quarantineErr.Error()
  return d,false,fmt.Errorf("quarantine stale WAL reader lease %q: %w",name,quarantineErr)
 }
 if !removed {
  d.RemovalIssue="lease was already removed before quarantine"
  return d,false,nil
 }
 return d,true,nil
}
