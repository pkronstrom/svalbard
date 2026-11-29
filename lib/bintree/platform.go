package bintree

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// Platform names the platform this process runs on the way a drive names its
// bin/<platform>/ folders, e.g. "macos-arm64" or "linux-x86_64".
func Platform() string {
	return NormalizePlatform(runtime.GOOS + "-" + runtime.GOARCH)
}

// NormalizePlatform returns the drive's name for a platform: "darwin-arm64"
// and "macos-aarch64" are both "macos-arm64", "linux-amd64" is
// "linux-x86_64". A name without an arch is returned as it is.
func NormalizePlatform(platform string) string {
	osName, archName, ok := strings.Cut(platform, "-")
	if !ok {
		return platform
	}
	if osName == "darwin" {
		osName = "macos"
	}
	switch archName {
	case "aarch64":
		archName = "arm64"
	case "amd64":
		archName = "x86_64"
	}
	return osName + "-" + archName
}

// Supported reports whether drives carry programs for platform, which must
// already be a drive name.
func Supported(platform string) bool {
	switch platform {
	case "macos-arm64", "macos-x86_64", "linux-arm64", "linux-x86_64":
		return true
	}
	return false
}

// Resolve finds the program name on the drive at driveRoot for this
// platform (see Find), and otherwise on PATH. An empty driveRoot or a
// platform drives carry nothing for goes straight to PATH.
func Resolve(driveRoot, name string) (string, error) {
	var driveErr error
	if platform := Platform(); driveRoot != "" && Supported(platform) {
		path, err := Find(name, driveRoot, platform)
		if err == nil {
			return path, nil
		}
		if !errors.Is(err, errNotFound) {
			driveErr = err // the drive has it but could not unpack it
		}
	}
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	if driveErr != nil {
		return "", driveErr
	}
	return "", fmt.Errorf("%s not found on the drive or in PATH", name)
}
