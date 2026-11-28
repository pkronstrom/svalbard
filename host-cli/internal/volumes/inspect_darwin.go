package volumes

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// Inspect describes the filesystem holding path, or its nearest existing
// parent when path does not exist yet.
func Inspect(path string) (Info, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(resolveExistingParent(path), &st); err != nil {
		return Info{}, err
	}
	return Info{
		MountPoint: unix.ByteSliceToString(st.Mntonname[:]),
		FSType:     unix.ByteSliceToString(st.Fstypename[:]),
		FSID:       fmt.Sprintf("%x:%x", uint32(st.Fsid.Val[0]), uint32(st.Fsid.Val[1])),
		FreeBytes:  int64(st.Bavail) * int64(st.Bsize),
		TotalBytes: int64(st.Blocks) * int64(st.Bsize),
	}, nil
}
