package volumes

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// Inspect describes the filesystem holding path, or its nearest existing
// parent when path does not exist yet.
func Inspect(path string) (Info, error) {
	path = resolveExistingParent(path)
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return Info{}, err
	}
	info := Info{
		FSID:       fmt.Sprintf("%x:%x", uint32(st.Fsid.Val[0]), uint32(st.Fsid.Val[1])),
		FreeBytes:  int64(st.Bavail) * int64(st.Bsize),
		TotalBytes: int64(st.Blocks) * int64(st.Bsize),
	}
	info.MountPoint, info.FSType = mountOf(path)
	return info, nil
}

// mountOf finds the mount holding path in /proc/self/mounts: the longest
// mount point that contains it.
func mountOf(path string) (mountPoint, fsType string) {
	f, err := os.Open("/proc/self/mounts")
	if err != nil {
		return "/", "unknown"
	}
	defer f.Close()
	mountPoint, fsType = "/", "unknown"
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 {
			continue
		}
		mp := strings.ReplaceAll(fields[1], `\040`, " ")
		if (path == mp || strings.HasPrefix(path, strings.TrimSuffix(mp, "/")+"/")) && len(mp) >= len(mountPoint) {
			mountPoint, fsType = mp, fields[2]
		}
	}
	return mountPoint, fsType
}
