package volumes

// Info describes the filesystem a path is on: where it is mounted, its
// type, an id that differs between filesystems, and the bytes free.
type Info struct {
	MountPoint string
	FSType     string
	FSID       string
	FreeBytes  int64
	TotalBytes int64
}
