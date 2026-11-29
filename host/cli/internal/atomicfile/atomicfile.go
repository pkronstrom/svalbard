// Package atomicfile replaces files so that a drive pulled mid-write keeps
// either the old file or the new one whole, never a torn or empty one. The
// drive keeps its own copy (drive/internal/atomicfile): internal packages
// cannot cross modules.
package atomicfile

import (
	"os"
	"path/filepath"
)

// Write replaces path with data through a temporary file in the same folder,
// synced before it is renamed over path.
func Write(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	// Best effort: exFAT and FAT drives take their modes from the mount, and
	// Linux refuses a chmod there.
	_ = tmp.Chmod(perm)
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
