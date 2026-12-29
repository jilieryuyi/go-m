package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestInspectWALReaderLeasesV1ReportsValidMalformedAndNonRegularEntries(t *testing.T) {
	dir := t.TempDir()
	lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := lease.Release(); err != nil {
			t.Errorf("release live lease: %v", err)
		}
	}()

	readerDir := filepath.Join(dir, resourceRecoveryTaskConsumerWALReaderDirectoryV1)
	malformedPath := filepath.Join(readerDir, "reader-malformed.lease")
	if err := os.WriteFile(malformedPath, []byte("pid=not-a-pid\ncreated_at=not-a-time\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(readerDir, "unexpected-directory"), 0700); err != nil {
		t.Fatal(err)
	}

	report, err := InspectFileResourceRecoveryTaskConsumerWALReaderLeasesV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Entries) != 3 {
		t.Fatalf("expected three lease entries, got %+v", report.Entries)
	}
	valid, malformed, nonRegular := 0, 0, 0
	for _, entry := range report.Entries {
		switch {
		case entry.Name == filepath.Base(lease.path):
			valid++
			if !entry.MetadataValid || entry.OwnerPID != os.Getpid() || entry.CreatedAt.IsZero() {
				t.Fatalf("live lease metadata was not parsed: %+v", entry)
			}
			if entry.ProcessIdentityAvailable {
				if entry.ProcessBootID == "" || entry.ProcessStatus != resourceRecoveryTaskConsumerWALProcessStatusRunningV1 {
					t.Fatalf("available process identity was not classified as running: %+v", entry)
				}
			} else if entry.ProcessStartTicks != 0 || entry.ProcessBootID != "" || entry.ProcessStatus != resourceRecoveryTaskConsumerWALProcessStatusUnknownV1 {
				t.Fatalf("unsupported process identity should remain unknown: %+v", entry)
			}
		case entry.Name == "reader-malformed.lease":
			malformed++
			if entry.MetadataValid || entry.MetadataIssue == "" {
				t.Fatalf("malformed lease was not diagnosed: %+v", entry)
			}
		case entry.Name == "unexpected-directory":
			nonRegular++
			if entry.RegularFile || entry.MetadataIssue == "" {
				t.Fatalf("non-regular lease entry was not diagnosed: %+v", entry)
			}
		}
	}
	if valid != 1 || malformed != 1 || nonRegular != 1 {
		t.Fatalf("unexpected diagnostic classifications: %+v", report.Entries)
	}
	if _, err := os.Stat(malformedPath); err != nil {
		t.Fatalf("inspection removed malformed lease: %v", err)
	}
}

func TestParseWALReaderLeaseMetadataV1RejectsAmbiguousMetadata(t *testing.T) {
	validTime := time.Now().UTC().Format(time.RFC3339Nano)
	cases := []struct {
		name string
		data string
	}{
		{name: "duplicate pid", data: "pid=1\npid=2\ncreated_at=" + validTime + "\n"},
		{name: "unknown field", data: "pid=1\ncreated_at=" + validTime + "\nstate=stale\n"},
		{name: "missing field", data: "pid=1\n"},
		{name: "nonpositive pid", data: "pid=0\ncreated_at=" + validTime + "\n"},
		{name: "invalid timestamp", data: "pid=1\ncreated_at=tomorrow\n"},
		{name: "invalid boot id", data: "pid=1\ncreated_at=" + validTime + "\nprocess_start_ticks=1\nprocess_boot_id=not-a-boot-id\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, _, _, err := parseResourceRecoveryTaskConsumerWALReaderLeaseMetadataV1([]byte(tc.data)); err == nil {
				t.Fatal("ambiguous metadata unexpectedly accepted")
			}
		})
	}
}


func TestWALReaderLeaseCrashHelperV1(t *testing.T) {
	if os.Getenv("GO_WAL_READER_LEASE_CRASH_HELPER") != "1" {
		return
	}
	dir := os.Getenv("GO_WAL_READER_LEASE_CRASH_DIR")
	if dir == "" {
		os.Exit(2)
	}
	if _, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir); err != nil {
		os.Exit(3)
	}
	// Deliberately bypass Release: the OS closes the descriptor but the durable
	// lease file remains, modeling an abrupt owner process exit.
	os.Exit(0)
}

func TestWALReaderLeaseV1SurvivesOwnerProcessExit(t *testing.T) {
	dir := t.TempDir()
	command := exec.Command(os.Args[0], "-test.run=^TestWALReaderLeaseCrashHelperV1$")
	command.Env = append(os.Environ(),
		"GO_WAL_READER_LEASE_CRASH_HELPER=1",
		"GO_WAL_READER_LEASE_CRASH_DIR="+dir,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("lease owner helper failed: %v: %s", err, output)
	}
	report, err := InspectFileResourceRecoveryTaskConsumerWALReaderLeasesV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Entries) != 1 {
		t.Fatalf("expected crashed owner's durable lease to remain visible, got %+v", report.Entries)
	}
	entry := report.Entries[0]
	if !entry.MetadataValid || entry.OwnerPID <= 0 || entry.CreatedAt.IsZero() {
		t.Fatalf("crashed owner's lease metadata was not preserved: %+v", entry)
	}
	gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	count, countErr := gate.ReaderCount()
	releaseErr := gate.Release()
	if countErr != nil {
		t.Fatal(countErr)
	}
	if releaseErr != nil {
		t.Fatal(releaseErr)
	}
	if count != 1 {
		t.Fatalf("crashed owner lease must remain fail-closed and count as active, got %d", count)
	}
}



func TestClassifyWALReaderLeaseProcessIdentityV1(t *testing.T) {
 boot := "01234567-89ab-cdef-0123-456789abcdef"
 otherBoot := "11234567-89ab-cdef-0123-456789abcdef"
 cases := []struct {
  name string
  pid int
  ticks uint64
  observed resourceRecoveryTaskConsumerWALProcessIdentityV1
  bootID string
  err error
  want string
 }{
  {name:"invalid",pid:0,ticks:0,want:resourceRecoveryTaskConsumerWALProcessStatusUnknownV1},
  {name:"same process",pid:42,ticks:100,bootID:boot,observed:resourceRecoveryTaskConsumerWALProcessIdentityV1{PID:42,StartTicks:100,BootID:boot,State:'S'},want:resourceRecoveryTaskConsumerWALProcessStatusRunningV1},
  {name:"pid reused",pid:42,ticks:100,bootID:boot,observed:resourceRecoveryTaskConsumerWALProcessIdentityV1{PID:42,StartTicks:101,BootID:boot,State:'S'},want:resourceRecoveryTaskConsumerWALProcessStatusPIDReusedV1},
  {name:"boot changed",pid:42,ticks:100,bootID:boot,observed:resourceRecoveryTaskConsumerWALProcessIdentityV1{PID:42,StartTicks:100,BootID:otherBoot,State:'S'},want:resourceRecoveryTaskConsumerWALProcessStatusBootChangedV1},
  {name:"zombie",pid:42,ticks:100,bootID:boot,observed:resourceRecoveryTaskConsumerWALProcessIdentityV1{PID:42,StartTicks:100,BootID:boot,State:'Z'},want:resourceRecoveryTaskConsumerWALProcessStatusExitedV1},
  {name:"unavailable",pid:42,ticks:100,bootID:boot,err:os.ErrPermission,want:resourceRecoveryTaskConsumerWALProcessStatusUnknownV1},
 }
 for _,tc:=range cases { t.Run(tc.name,func(t *testing.T) {
  got:=classifyObservedResourceRecoveryTaskConsumerWALProcessIdentityV1(tc.pid,tc.ticks,tc.bootID,tc.observed,tc.err)
  if got!=tc.want { t.Fatalf("got %q want %q",got,tc.want) }
 }) }
}

func TestParseWALReaderLeaseMetadataV1SupportsLegacyAndProcessIdentity(t *testing.T) {
 when := "2026-12-07T00:00:00Z"
 cases := []struct{name,data string; want uint64}{
  {"legacy", "pid=42\ncreated_at="+when+"\n", 0},
  {"intermediate", "pid=42\ncreated_at="+when+"\nprocess_start_ticks=12345\n", 12345},
  {"identity", "pid=42\ncreated_at="+when+"\nprocess_start_ticks=12345\nprocess_boot_id=01234567-89ab-cdef-0123-456789abcdef\n", 12345},
 }
 for _,tc:=range cases { t.Run(tc.name,func(t *testing.T) {
  pid,created,ticks,bootID,err:=parseResourceRecoveryTaskConsumerWALReaderLeaseMetadataV1([]byte(tc.data))
  if err!=nil { t.Fatal(err) }
  if pid!=42 || created.IsZero() || ticks!=tc.want || (tc.name=="identity" && bootID!="01234567-89ab-cdef-0123-456789abcdef") || (tc.name!="identity" && bootID!="") { t.Fatalf("got pid=%d created=%v ticks=%d boot=%q",pid,created,ticks,bootID) }
 }) }
}

func TestLegacyWALReaderLeaseRemainsUnknownAndCountedV1(t *testing.T) {
 dir:=t.TempDir()
 readerDir:=filepath.Join(dir,resourceRecoveryTaskConsumerWALReaderDirectoryV1)
 if err:=os.MkdirAll(readerDir,0700); err!=nil { t.Fatal(err) }
 legacy:=filepath.Join(readerDir,"reader-legacy.lease")
 metadata:="pid=424242\ncreated_at="+time.Now().UTC().Format(time.RFC3339Nano)+"\n"
 if err:=os.WriteFile(legacy,[]byte(metadata),0600); err!=nil { t.Fatal(err) }
 report,err:=InspectFileResourceRecoveryTaskConsumerWALReaderLeasesV1(dir)
 if err!=nil { t.Fatal(err) }
 if len(report.Entries)!=1 { t.Fatalf("expected one legacy entry, got %+v",report.Entries) }
 entry:=report.Entries[0]
 if !entry.MetadataValid || entry.ProcessIdentityAvailable || entry.ProcessStatus!=resourceRecoveryTaskConsumerWALProcessStatusUnknownV1 {
  t.Fatalf("legacy lease must remain identity-unknown: %+v",entry)
 }
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil { t.Fatal(err) }
 count,countErr:=gate.ReaderCount()
 releaseErr:=gate.Release()
 if countErr!=nil { t.Fatal(countErr) }
 if releaseErr!=nil { t.Fatal(releaseErr) }
 if count!=1 { t.Fatalf("legacy lease must remain counted fail-closed, got %d",count) }
 if _,err:=os.Stat(legacy); err!=nil { t.Fatalf("legacy lease was unexpectedly removed: %v",err) }
}
