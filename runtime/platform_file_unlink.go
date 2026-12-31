package runtime

import "runtime"

// hostsUnlinkOpenFiles reports whether the host allows a path to be unlinked
// while a descriptor for it is still open. POSIX hosts keep the inode alive
// until the last descriptor closes; Windows refuses the unlink with a sharing
// violation. Callers that must keep a descriptor for retry use this to decide
// whether the close has to move ahead of the removal.
func hostsUnlinkOpenFiles() bool { return runtime.GOOS != "windows" }
