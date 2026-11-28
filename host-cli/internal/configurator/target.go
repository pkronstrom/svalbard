package configurator

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var (
	errBadTarget     = errors.New("choose a full folder path, starting with /")
	errVaultAtTarget = errors.New("a vault already exists there; open it instead")
)

// inspectTarget checks path as the place for a new vault.
func inspectTarget(path string) (targetInfo, error) {
	if !filepath.IsAbs(path) {
		return targetInfo{}, errBadTarget
	}
	path = filepath.Clean(path)
	if _, err := os.Stat(filepath.Join(path, "manifest.yaml")); err == nil {
		return targetInfo{}, fmt.Errorf("%w (%s)", errVaultAtTarget, path)
	}
	return targetInfo{Path: path}, nil
}
