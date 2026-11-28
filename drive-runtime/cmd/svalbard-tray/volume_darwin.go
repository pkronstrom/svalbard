package main

import (
	"fmt"
	"strings"

	"golang.org/x/sys/unix"
)

func mountedVolume(root string) (volume, error) {
	var fs unix.Statfs_t
	if err := unix.Statfs(root, &fs); err != nil {
		return volume{}, err
	}
	v := volume{mount: unix.ByteSliceToString(fs.Mntonname[:]), device: unix.ByteSliceToString(fs.Mntfromname[:])}
	if !strings.HasPrefix(v.mount, "/Volumes/") || !strings.HasPrefix(v.device, "/dev/disk") {
		return volume{}, fmt.Errorf("the vault is not on a disk mounted under /Volumes")
	}
	return v, nil
}

func unmount(v volume) error {
	_, err := systemCommand("/usr/sbin/diskutil", "unmount", v.device)
	return err
}
