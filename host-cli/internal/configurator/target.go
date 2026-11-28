package configurator

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pkronstrom/svalbard/host-cli/internal/volumes"
)

var (
	errBadTarget     = errors.New("choose a full folder path, starting with /")
	errVaultAtTarget = errors.New("a vault already exists there; open it instead")
)

// inspectFS describes the filesystem a path is on; tests replace it.
var inspectFS = volumes.Inspect

// inspectTarget checks path as the place for a new vault and records the
// filesystem it is on.
func inspectTarget(path string) (targetInfo, error) {
	if !filepath.IsAbs(path) {
		return targetInfo{}, errBadTarget
	}
	path = filepath.Clean(path)
	if err := noVaultAt(path); err != nil {
		return targetInfo{}, err
	}
	fs, err := inspectFS(path)
	if err != nil {
		return targetInfo{}, fmt.Errorf("cannot read the disk at %s: %w", path, err)
	}
	volume := filepath.Base(fs.MountPoint)
	if fs.MountPoint == "/" || fs.MountPoint == "" {
		volume = "This computer"
	}
	return targetInfo{Path: path, MountPoint: fs.MountPoint, Volume: volume, FSType: fs.FSType, FreeBytes: fs.FreeBytes, FSID: fs.FSID}, nil
}

// stillSame reports whether the target is still on the filesystem mounted
// where it was when chosen, with no vault created there since. A stick
// plugged in again mounts at the same place under a new filesystem id, so
// the id is not compared.
func (t targetInfo) stillSame() error {
	if err := noVaultAt(t.Path); err != nil {
		return err
	}
	fs, err := inspectFS(t.Path)
	if err != nil || fs.MountPoint != t.MountPoint {
		return ErrVaultReplaced
	}
	return nil
}

func noVaultAt(path string) error {
	if _, err := os.Stat(filepath.Join(path, "manifest.yaml")); err == nil {
		return fmt.Errorf("%w (%s)", errVaultAtTarget, path)
	}
	return nil
}
