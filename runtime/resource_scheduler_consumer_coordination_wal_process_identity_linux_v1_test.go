//go:build linux

package runtime

import (
	"os"
	"testing"
)

func TestParseWALProcessStatV1HandlesParenthesesInCommand(t *testing.T) {
	// Fields following the final ')' begin at field 3. The twentieth token
	// in that suffix is field 22 (starttime).
	stat := "123 (worker ) with spaces) S"
	for i := 4; i <= 21; i++ {
		stat += " 1"
	}
	stat += " 987654 23 24"
	got, err := parseResourceRecoveryTaskConsumerWALProcessStatV1(123, stat)
	if err != nil {
		t.Fatal(err)
	}
	if got.PID != 123 || got.State != 'S' || got.StartTicks != 987654 {
		t.Fatalf("unexpected process identity: %+v", got)
	}
}

func TestParseWALProcessStatV1RejectsMalformedInput(t *testing.T) {
	for _, stat := range []string{"", "123 worker S", "123 (worker) S", "123 (worker) Q 1 2", "124 (worker) S 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 987654"} {
		if _, err := parseResourceRecoveryTaskConsumerWALProcessStatV1(123, stat); err == nil {
			t.Errorf("accepted malformed proc stat %q", stat)
		}
	}
}

func TestReadWALProcessIdentityV1ForCurrentProcess(t *testing.T) {
	got, err := readResourceRecoveryTaskConsumerWALProcessIdentityV1(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if got.PID != os.Getpid() || got.BootID == "" || got.State == 0 || !validResourceRecoveryTaskConsumerWALBootIDV1(got.BootID) {
		t.Fatalf("invalid current process identity: %+v", got)
	}
}
