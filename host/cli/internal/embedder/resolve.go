package embedder

import (
	"fmt"

	"github.com/pkronstrom/svalbard/lib/bintree"
)

// resolveBinary locates a named binary on the drive the way the drive
// runtime does (bintree.Find: <archive>.unpacked first, an archive without a
// tree unpacked into one), then falls back to the system PATH.
func resolveBinary(name, driveRoot string) (string, error) {
	path, err := bintree.Resolve(driveRoot, name)
	if err != nil {
		return "", fmt.Errorf("embedder: %w", err)
	}
	return path, nil
}
