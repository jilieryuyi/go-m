package runtime

import (
 "errors"
 "fmt"
 "os"
 "path/filepath"
 "sync"
 "time"
)

const (
 resourceRecoveryTaskConsumerWALReaderDirectoryV1 = ".wal-retention.readers"
 resourceRecoveryTaskConsumerWALReaderGateV1 = ".wal-retention.readers.gate.lock"
 resourceRecoveryTaskConsumerWALRetentionFenceNameV1 = ".wal-retention.lock"
)
var (
 ErrResourceRecoveryTaskConsumerWALRetentionInProgressV1 = errors.New("WAL retention transaction is in progress")
 ErrResourceRecoveryTaskConsumerWALActiveReadersV1 = errors.New("WAL retention is blocked by active reader leases")
 ErrResourceRecoveryTaskConsumerWALReaderLeaseLostV1 = errors.New("WAL reader lease ownership was lost")
 errResourceRecoveryTaskConsumerWALProcessIdentityUnsupportedV1 = errors.New("process-instance identity is unsupported on this platform")
)
func validateResourceRecoveryTaskConsumerWALReaderDirectoryV1(directory string) error {
	info, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("WAL reader lease path is not a real directory: %s", directory)
	}
	return nil
}

type FileResourceRecoveryTaskConsumerWALReaderGateV1 struct { directory string; lock *fileResourceRecoveryTaskConsumerWALLockV1 }
func AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(directory string)(*FileResourceRecoveryTaskConsumerWALReaderGateV1,error){
 if directory==""{return nil,fmt.Errorf("empty WAL reader gate directory")}
 absolute,err:=filepath.Abs(directory);if err!=nil{return nil,err}
 if err=os.MkdirAll(absolute,0700);err!=nil{return nil,err}
 lock,err:=acquireFileResourceRecoveryTaskConsumerWALLockV1(filepath.Join(absolute,resourceRecoveryTaskConsumerWALReaderGateV1));if err!=nil{return nil,err}
 return &FileResourceRecoveryTaskConsumerWALReaderGateV1{absolute,lock},nil
}
func(g *FileResourceRecoveryTaskConsumerWALReaderGateV1)ReaderCount()(int,error){
 if g==nil||g.lock==nil{return 0,fmt.Errorf("WAL reader gate is not held")}
 readerDir := filepath.Join(g.directory, resourceRecoveryTaskConsumerWALReaderDirectoryV1)
 if err := validateResourceRecoveryTaskConsumerWALReaderDirectoryV1(readerDir); err != nil {
  if errors.Is(err, os.ErrNotExist) { return 0, nil }
  return 0, err
 }
 entries, err := os.ReadDir(readerDir)
 if err != nil { return 0, err }
 return len(entries), nil
}
func(g *FileResourceRecoveryTaskConsumerWALReaderGateV1)Release()error{if g==nil||g.lock==nil{return nil};l:=g.lock;g.lock=nil;return l.release()}
type FileResourceRecoveryTaskConsumerWALReaderLeaseV1 struct {
	mu sync.Mutex
	path string
	file *os.File
	info os.FileInfo
	removed bool
	directorySynced bool
	removeFile func(string) error
	renameFile func(string,string) error
	syncDirectory func(string) error
}
func AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(directory string) (*FileResourceRecoveryTaskConsumerWALReaderLeaseV1, error) {
	return acquireFileResourceRecoveryTaskConsumerWALReaderLeaseWithSyncV1(directory, syncResourceRecoveryTaskConsumerWALDirectoryV1)
}

// acquireFileResourceRecoveryTaskConsumerWALReaderLeaseWithSyncV1 isolates
// setup directory durability for tests; production always uses the real sync.
func acquireFileResourceRecoveryTaskConsumerWALReaderLeaseWithSyncV1(
	directory string,
	syncDirectory func(string) error,
) (retLease *FileResourceRecoveryTaskConsumerWALReaderLeaseV1, retErr error) {
 if syncDirectory == nil { return nil, fmt.Errorf("nil WAL reader lease directory sync function") }
 if directory==""{return nil,fmt.Errorf("empty WAL reader lease directory")}
 absolute,err:=filepath.Abs(directory);if err!=nil{return nil,err}
 if err=os.MkdirAll(absolute,0700);err!=nil{return nil,err}
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(absolute);if err!=nil{return nil,err}
 defer func(){if releaseErr:=gate.Release();releaseErr!=nil{retErr=errors.Join(retErr,releaseErr);if retLease!=nil{_ = retLease.Release();retLease=nil}}}()
 if _,err=os.Lstat(filepath.Join(absolute,resourceRecoveryTaskConsumerWALRetentionFenceNameV1));err==nil{return nil,ErrResourceRecoveryTaskConsumerWALRetentionInProgressV1}else if !errors.Is(err,os.ErrNotExist){return nil,err}
 dir:=filepath.Join(absolute,resourceRecoveryTaskConsumerWALReaderDirectoryV1)
 if err=os.MkdirAll(dir,0700);err!=nil{return nil,err}
 if err=validateResourceRecoveryTaskConsumerWALReaderDirectoryV1(dir);err!=nil{return nil,err}
 if err=syncDirectory(absolute);err!=nil{return nil,err}
 f,err:=os.CreateTemp(dir,"reader-*.lease");if err!=nil{return nil,err}
 l:=&FileResourceRecoveryTaskConsumerWALReaderLeaseV1{
		path:f.Name(), file:f,
		removeFile:os.Remove,
		renameFile:os.Rename,
		syncDirectory:syncDirectory,
	}
 cleanup:=func(cause error)(*FileResourceRecoveryTaskConsumerWALReaderLeaseV1,error){
  info,se:=f.Stat();ce:=f.Close();var re error
  if se==nil{if cur,e:=os.Lstat(l.path);e==nil&&os.SameFile(info,cur){re=os.Remove(l.path);if re==nil{re=syncDirectory(dir)}}else if e!=nil&&!errors.Is(e,os.ErrNotExist){re=e}else if e==nil{re=ErrResourceRecoveryTaskConsumerWALReaderLeaseLostV1}}else{re=se}
  return nil,errors.Join(cause,ce,re)
 }
 if err=f.Chmod(0600);err!=nil{return cleanup(err)}
 identity, identityErr := readResourceRecoveryTaskConsumerWALProcessIdentityV1(os.Getpid())
 if identityErr != nil && !errors.Is(identityErr, errResourceRecoveryTaskConsumerWALProcessIdentityUnsupportedV1) { return cleanup(identityErr) }
 metadata := fmt.Sprintf("pid=%d\ncreated_at=%s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339Nano))
 if identityErr == nil { metadata += fmt.Sprintf("process_start_ticks=%d\nprocess_boot_id=%s\n", identity.StartTicks, identity.BootID) }
 if _, err = f.WriteString(metadata); err != nil { return cleanup(err) }
 if err=f.Sync();err!=nil{return cleanup(err)}
 l.info,err=f.Stat();if err!=nil{return cleanup(err)}
 if err=syncDirectory(dir);err!=nil{return cleanup(err)}
 return l,nil
}
// Release removes only the inode created by this lease. A failed unlink keeps
// the descriptor and ownership state so the caller can retry; a failed
// directory sync likewise remains retryable after the name has been removed.
func(l *FileResourceRecoveryTaskConsumerWALReaderLeaseV1)Release()error{
	if l==nil{return nil}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released(){return nil}
	if !l.removed {
		cur,err:=os.Lstat(l.path)
		if errors.Is(err,os.ErrNotExist) {
			return errors.Join(ErrResourceRecoveryTaskConsumerWALReaderLeaseLostV1,l.closeHandle())
		}
		if err!=nil{return err}
		if l.info==nil || !os.SameFile(l.info,cur) {
			return errors.Join(ErrResourceRecoveryTaskConsumerWALReaderLeaseLostV1,l.closeHandle())
		}
		// Detach the name before unlinking. Revalidate even after the descriptor
		// is closed so a failed attempt can never turn a retry into blind unlink.
		if err:=l.closeHandle();err!=nil{return err}
		remove:=l.removeFile
		if remove==nil { remove=os.Remove }
		rename:=l.renameFile
		if rename==nil { rename=os.Rename }
		removed,err:=quarantineAndRemoveVerifiedWALReaderLeaseV1(l.path,l.info,rename,remove)
		if err!=nil{return err}
		if !removed{return ErrResourceRecoveryTaskConsumerWALReaderLeaseLostV1}
		l.removed=true
	}
	if !l.directorySynced {
		syncDirectory:=l.syncDirectory
		if syncDirectory==nil { syncDirectory=syncResourceRecoveryTaskConsumerWALDirectoryV1 }
		if err:=syncDirectory(filepath.Dir(l.path));err!=nil{return err}
		l.directorySynced=true
	}
	return l.closeHandle()
}

func(l *FileResourceRecoveryTaskConsumerWALReaderLeaseV1)released()bool{
	return l.file==nil&&l.removed&&l.directorySynced
}

func(l *FileResourceRecoveryTaskConsumerWALReaderLeaseV1)closeHandle()error{
	if l.file==nil{return nil}
	f:=l.file
	l.file=nil
	return f.Close()
}

 
// ReadVerifiedResourceRecoveryTaskConsumerWALSegmentWithLeaseV1 protects the
// complete filesystem read against concurrent retention. Returned bytes are
// detached from the file; the lease is released after verification and close.
func ReadVerifiedResourceRecoveryTaskConsumerWALSegmentWithLeaseV1(
 directory string, segment ResourceRecoveryTaskConsumerWALSegmentV1,
) ([]byte,error) {
 lease,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(directory)
 if err!=nil{return nil,fmt.Errorf("acquire WAL segment reader lease: %w",err)}
 data,readErr:=ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1(directory,segment)
 releaseErr:=lease.Release()
 if readErr!=nil{return nil,errors.Join(readErr,releaseErr)}
 if releaseErr!=nil{return nil,fmt.Errorf("release WAL segment reader lease: %w",releaseErr)}
 return data,nil
}
