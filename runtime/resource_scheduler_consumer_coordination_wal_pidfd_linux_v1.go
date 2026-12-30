//go:build linux && (amd64 || arm64)

package runtime

import (
	"errors"
	"fmt"
	stdruntime "runtime"
	"syscall"
	"unsafe"
)

var errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1 = errors.New("Linux pidfd is unsupported by this kernel or platform")

const (
	resourceRecoveryTaskConsumerWALPIDFDOpenSyscallV1 = 434
	resourceRecoveryTaskConsumerWALPollSyscallV1      = 7
	resourceRecoveryTaskConsumerWALPollInV1           = 0x001
	resourceRecoveryTaskConsumerWALPollErrV1          = 0x008
	resourceRecoveryTaskConsumerWALPollHupV1          = 0x010
	resourceRecoveryTaskConsumerWALPollNvalV1         = 0x020
)

type resourceRecoveryTaskConsumerWALPollFDV1 struct {
	FD      int32
	Events  int16
	Revents int16
}

// openResourceRecoveryTaskConsumerWALPIDFDV1 binds a descriptor to the
// process instance currently referenced by pid. The descriptor remains bound
// even if the numeric PID is later reused.
func openResourceRecoveryTaskConsumerWALPIDFDV1(pid int) (int, error) {
	if pid <= 0 {
		return -1, fmt.Errorf("invalid process id %d", pid)
	}
	fd, _, errno := syscall.Syscall(resourceRecoveryTaskConsumerWALPIDFDOpenSyscallV1, uintptr(pid), 0, 0)
	if errno != 0 {
		if errno == syscall.ENOSYS || errno == syscall.EINVAL || errno == syscall.EOPNOTSUPP || errno == syscall.EPERM || errno == syscall.EACCES {
			return -1, fmt.Errorf("%w: %v", errResourceRecoveryTaskConsumerWALPIDFDUnsupportedV1, errno)
		}
		return -1, fmt.Errorf("pidfd_open for pid %d: %w", pid, errno)
	}
	return int(fd), nil
}

// resourceRecoveryTaskConsumerWALPIDFDExitedV1 reports whether the process
// referenced by fd has exited. A zero-timeout poll keeps this check bounded.
func resourceRecoveryTaskConsumerWALPIDFDExitedV1(fd int) (bool, error) {
	if fd < 0 {
		return false, fmt.Errorf("invalid pidfd %d", fd)
	}
	pfd := resourceRecoveryTaskConsumerWALPollFDV1{FD: int32(fd), Events: resourceRecoveryTaskConsumerWALPollInV1}
	for {
		_, _, errno := syscall.Syscall(resourceRecoveryTaskConsumerWALPollSyscallV1, uintptr(unsafe.Pointer(&pfd)), 1, 0)
		stdruntime.KeepAlive(&pfd)
		if errno == syscall.EINTR {
			continue
		}
		if errno != 0 {
			return false, fmt.Errorf("poll pidfd %d: %w", fd, errno)
		}
		if pfd.Revents&resourceRecoveryTaskConsumerWALPollNvalV1 != 0 {
			return false, fmt.Errorf("poll reported invalid pidfd %d", fd)
		}
		if pfd.Revents&resourceRecoveryTaskConsumerWALPollErrV1 != 0 {
			return false, fmt.Errorf("poll reported unexpected pidfd events %#x", pfd.Revents)
		}
		// Linux reports POLLIN|POLLHUP (0x11) when a pidfd's process exits.
		// HUP is expected with POLLIN; POLLIN remains the exit indication.
		if pfd.Revents&resourceRecoveryTaskConsumerWALPollHupV1 != 0 && pfd.Revents&resourceRecoveryTaskConsumerWALPollInV1 == 0 {
			return false, fmt.Errorf("poll reported unexpected pidfd events %#x", pfd.Revents)
		}
		return pfd.Revents&resourceRecoveryTaskConsumerWALPollInV1 != 0, nil
	}
}

func closeResourceRecoveryTaskConsumerWALPIDFDV1(fd int) error {
	if fd < 0 {
		return nil
	}
	if err := syscall.Close(fd); err != nil {
		return fmt.Errorf("close pidfd %d: %w", fd, err)
	}
	return nil
}

func classifyResourceRecoveryTaskConsumerWALProcessIdentityWithPIDFDV1(pid int, startTicks uint64, bootID string) string {
	if pid <= 0 || bootID == "" {
		return resourceRecoveryTaskConsumerWALProcessStatusUnknownV1
	}
	fd, err := openResourceRecoveryTaskConsumerWALPIDFDV1(pid)
	if errors.Is(err, syscall.ESRCH) {
		return resourceRecoveryTaskConsumerWALProcessStatusExitedV1
	}
	if err != nil {
		return resourceRecoveryTaskConsumerWALProcessStatusUnknownV1
	}
	defer closeResourceRecoveryTaskConsumerWALPIDFDV1(fd)
	observed, identityErr := readResourceRecoveryTaskConsumerWALProcessIdentityV1(pid)
	if identityErr != nil {
		exited, pollErr := resourceRecoveryTaskConsumerWALPIDFDExitedV1(fd)
		if pollErr == nil && exited {
			return resourceRecoveryTaskConsumerWALProcessStatusExitedV1
		}
		return resourceRecoveryTaskConsumerWALProcessStatusUnknownV1
	}
	if observed.PID != pid || observed.BootID == "" {
		return resourceRecoveryTaskConsumerWALProcessStatusUnknownV1
	}
	if observed.BootID != bootID {
		return resourceRecoveryTaskConsumerWALProcessStatusBootChangedV1
	}
	if observed.StartTicks != startTicks {
		return resourceRecoveryTaskConsumerWALProcessStatusPIDReusedV1
	}
	exited, pollErr := resourceRecoveryTaskConsumerWALPIDFDExitedV1(fd)
	if pollErr != nil {
		return resourceRecoveryTaskConsumerWALProcessStatusUnknownV1
	}
	if exited || observed.State == 'Z' || observed.State == 'X' {
		return resourceRecoveryTaskConsumerWALProcessStatusExitedV1
	}
	return resourceRecoveryTaskConsumerWALProcessStatusRunningV1
}