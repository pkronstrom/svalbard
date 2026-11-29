package binary

import (
	"github.com/pkronstrom/svalbard/drive/internal/platform"
	"github.com/pkronstrom/svalbard/lib/bintree"
)

// Resolve finds name on the drive for this platform, then on PATH.
func Resolve(name, driveRoot string) (string, error) {
	if _, err := platform.Detect(); err != nil {
		return "", err
	}
	return bintree.Resolve(driveRoot, name)
}

// ResolveOnDrive is Resolve without the host's PATH, for a tool whose
// version matters: a host install would be another release, started with
// state written for the one on the drive. Archives are unpacked and found as
// the host CLI does it (see bintree.Find).
func ResolveOnDrive(name, driveRoot string) (string, error) {
	platformName, err := platform.Detect()
	if err != nil {
		return "", err
	}
	return bintree.Find(name, driveRoot, platformName)
}
