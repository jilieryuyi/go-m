package runtime

import (
 "bufio"
 "errors"
 "fmt"
 "io"
 "os"
 "path/filepath"
 "strconv"
 "strings"
 "time"
)

type ResourceRecoveryTaskConsumerWALReaderLeaseDiagnosticV1 struct {
 Name string
 RegularFile bool
 Size int64
 ModifiedAt time.Time
 MetadataValid bool
 OwnerPID int
 ProcessStartTicks uint64
 ProcessBootID string
 ProcessIdentityAvailable bool
 ProcessStatus string
 CreatedAt time.Time
 MetadataIssue string
 RemovalIssue string
}

type ResourceRecoveryTaskConsumerWALReaderLeaseReportV1 struct {
 Directory string
 Entries []ResourceRecoveryTaskConsumerWALReaderLeaseDiagnosticV1
}

func InspectFileResourceRecoveryTaskConsumerWALReaderLeasesV1(directory string) (report ResourceRecoveryTaskConsumerWALReaderLeaseReportV1, retErr error) {
 if directory == "" { return report, fmt.Errorf("empty WAL reader lease inspection directory") }
 absolute, err := filepath.Abs(directory)
 if err != nil { return report, fmt.Errorf("resolve WAL reader lease directory: %w", err) }
 gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(absolute)
 if err != nil { return report, fmt.Errorf("acquire WAL reader gate for inspection: %w", err) }
 defer func() { if e := gate.Release(); e != nil { retErr = errors.Join(retErr, fmt.Errorf("release WAL reader gate after inspection: %w", e)) } }()
 entries, err := os.ReadDir(filepath.Join(absolute, resourceRecoveryTaskConsumerWALReaderDirectoryV1))
 if errors.Is(err, os.ErrNotExist) { err = nil }
 if err != nil { return report, fmt.Errorf("read WAL reader lease directory: %w", err) }
 report.Directory = absolute
 for _, entry := range entries {
  d := ResourceRecoveryTaskConsumerWALReaderLeaseDiagnosticV1{Name: entry.Name()}
  path := filepath.Join(absolute, resourceRecoveryTaskConsumerWALReaderDirectoryV1, entry.Name())
  info, e := os.Lstat(path)
  if e != nil { d.MetadataIssue = fmt.Sprintf("lstat lease entry: %v", e); report.Entries = append(report.Entries,d); continue }
  d.RegularFile, d.Size, d.ModifiedAt = info.Mode().IsRegular(), info.Size(), info.ModTime()
  if !d.RegularFile { d.MetadataIssue = "lease entry is not a regular file"; report.Entries=append(report.Entries,d); continue }
  f,e:=os.Open(path)
  if e!=nil { d.MetadataIssue=fmt.Sprintf("open lease metadata: %v",e); report.Entries=append(report.Entries,d); continue }
  opened,e:=f.Stat()
  if e!=nil || !os.SameFile(info,opened) {
   if e!=nil { d.MetadataIssue=fmt.Sprintf("stat opened lease: %v",e) } else { d.MetadataIssue="lease entry changed while being inspected" }
   _=f.Close(); report.Entries=append(report.Entries,d); continue
  }
  raw,readErr:=io.ReadAll(io.LimitReader(f,4097)); closeErr:=f.Close()
  if readErr!=nil || closeErr!=nil { d.MetadataIssue=fmt.Sprintf("read lease metadata: %v",errors.Join(readErr,closeErr)); report.Entries=append(report.Entries,d); continue }
  if len(raw)>4096 { d.MetadataIssue="lease metadata exceeds 4096 bytes"; report.Entries=append(report.Entries,d); continue }
  pid,created,ticks,bootID,parseErr:=parseResourceRecoveryTaskConsumerWALReaderLeaseMetadataV1(raw)
  if parseErr!=nil { d.MetadataIssue=parseErr.Error() } else {
   d.MetadataValid=true; d.OwnerPID=pid; d.CreatedAt=created; d.ProcessStartTicks=ticks; d.ProcessBootID=bootID; d.ProcessIdentityAvailable=bootID!=""
   d.ProcessStatus = classifyResourceRecoveryTaskConsumerWALProcessIdentityV1(pid, ticks, bootID)
  }
  report.Entries=append(report.Entries,d)
 }
 return report,nil
}

// The two-field format is accepted for old durable leases. New leases include
// process_start_ticks; missing identity is diagnostic-only and never proof of staleness.
// Historical two-field and intermediate three-field records remain readable.
// Only records carrying both start ticks and boot ID have a complete identity.
func parseResourceRecoveryTaskConsumerWALReaderLeaseMetadataV1(metadata []byte) (int,time.Time,uint64,string,error) {
 scanner:=bufio.NewScanner(strings.NewReader(string(metadata)))
 scanner.Buffer(make([]byte,256),4096)
 var pidText,createdText,ticksText,bootIDText string
 lineCount:=0
 for scanner.Scan() {
  lineCount++
  key,value,ok:=strings.Cut(scanner.Text(),"=")
  if !ok || value=="" { return 0,time.Time{},0,"",fmt.Errorf("malformed reader lease metadata line %d",lineCount) }
  switch key {
  case "pid":
   if pidText!="" { return 0,time.Time{},0,"",fmt.Errorf("duplicate reader lease pid field") }; pidText=value
  case "created_at":
   if createdText!="" { return 0,time.Time{},0,"",fmt.Errorf("duplicate reader lease created_at field") }; createdText=value
  case "process_start_ticks":
   if ticksText!="" { return 0,time.Time{},0,"",fmt.Errorf("duplicate reader lease process_start_ticks field") }; ticksText=value
  case "process_boot_id":
   if bootIDText!="" { return 0,time.Time{},0,"",fmt.Errorf("duplicate reader lease process_boot_id field") }; bootIDText=value
  default:
   return 0,time.Time{},0,"",fmt.Errorf("unknown reader lease metadata field %q",key)
  }
 }
 if err:=scanner.Err(); err!=nil { return 0,time.Time{},0,"",fmt.Errorf("scan reader lease metadata: %w",err) }
 if lineCount<2 || lineCount>4 || pidText=="" || createdText=="" || (lineCount>=3 && ticksText=="") || (lineCount==4 && bootIDText=="") || (bootIDText!="" && ticksText=="") {
  return 0,time.Time{},0,"",fmt.Errorf("reader lease metadata must contain pid, created_at, and optional process identity fields")
 }
 pid,err:=strconv.Atoi(pidText)
 if err!=nil || pid<=0 { return 0,time.Time{},0,"",fmt.Errorf("invalid reader lease pid %q",pidText) }
 created,err:=time.Parse(time.RFC3339Nano,createdText)
 if err!=nil { return 0,time.Time{},0,"",fmt.Errorf("invalid reader lease created_at %q",createdText) }
 var ticks uint64
 if ticksText!="" { ticks,err=strconv.ParseUint(ticksText,10,64); if err!=nil { return 0,time.Time{},0,"",fmt.Errorf("invalid reader lease process_start_ticks %q",ticksText) } }
 if bootIDText!="" && !validResourceRecoveryTaskConsumerWALBootIDV1(bootIDText) {
  return 0,time.Time{},0,"",fmt.Errorf("invalid reader lease process_boot_id %q",bootIDText)
 }
 return pid,created,ticks,bootIDText,nil
}
