//go:build linux

package runtime

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// resourceRecoveryTaskConsumerWALProcessIdentityV1 is an OS-backed identity
// for one process instance. PID alone is deliberately insufficient because
// the kernel may reuse it after process exit.
type resourceRecoveryTaskConsumerWALProcessIdentityV1 struct {
	PID       int
	StartTicks uint64
	State     byte
}

// readResourceRecoveryTaskConsumerWALProcessIdentityV1 reads Linux procfs
// field 22 (starttime). It returns an error rather than guessing when procfs
// is unavailable, inaccessible, or malformed.
func readResourceRecoveryTaskConsumerWALProcessIdentityV1(pid int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
	if pid <= 0 {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, fmt.Errorf("invalid process id %d", pid)
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, fmt.Errorf("read process stat for pid %d: %w", pid, err)
	}
	return parseResourceRecoveryTaskConsumerWALProcessStatV1(pid, string(data))
}

// parseResourceRecoveryTaskConsumerWALProcessStatV1 handles comm values that
// contain spaces and ')' by locating the final ')' before splitting fields.
func parseResourceRecoveryTaskConsumerWALProcessStatV1(pid int, stat string) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
	if pid <= 0 {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, fmt.Errorf("invalid process id %d", pid)
	}
	close := strings.LastIndexByte(stat, ')')
	if close < 0 || close+1 >= len(stat) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, fmt.Errorf("malformed proc stat command field")
	}
	fields := strings.Fields(stat[close+1:])
	// fields[0] is field 3 (state); fields[19] is field 22 (starttime).
	if len(fields) <= 19 || len(fields[0]) != 1 {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, fmt.Errorf("proc stat lacks state or starttime fields")
	}
	state := fields[0][0]
	if !strings.ContainsRune(" आरSDTtXZPI", rune(state)) || state == ' ' {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, fmt.Errorf("invalid proc stat state %q", state)
	}
	startTicks, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil || startTicks == 0 {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, fmt.Errorf("invalid proc stat starttime %q", fields[19])
	}
	return resourceRecoveryTaskConsumerWALProcessIdentityV1{PID: pid, StartTicks: startTicks, State: state}, nil
}
