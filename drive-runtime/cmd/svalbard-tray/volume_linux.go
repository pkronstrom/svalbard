package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

func mountedVolume(root string) (volume, error) {
	if _, err := exec.LookPath("udisksctl"); err != nil {
		return volume{}, err
	}
	out, err := systemCommand("findmnt", "--json", "--output", "SOURCE,TARGET", "--target", root)
	if err != nil {
		return volume{}, err
	}
	var info struct {
		Filesystems []struct{ Source, Target string }
	}
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return volume{}, err
	}
	if len(info.Filesystems) != 1 {
		return volume{}, fmt.Errorf("drive mount is ambiguous")
	}
	fs := info.Filesystems[0]
	if !(strings.HasPrefix(fs.Target, "/media/") || strings.HasPrefix(fs.Target, "/run/media/") || strings.HasPrefix(fs.Target, "/mnt/")) ||
		!strings.HasPrefix(fs.Source, "/dev/") {
		return volume{}, fmt.Errorf("the vault is not on a removable disk mount")
	}
	return volume{mount: fs.Target, device: fs.Source}, nil
}

func unmount(v volume) error {
	_, err := systemCommand("udisksctl", "unmount", "--block-device", v.device, "--no-user-interaction")
	return err
}
