package platform

import (
	"fmt"
	"runtime"
	"sort"

	"github.com/pkronstrom/svalbard/lib/bintree"
)

// EnvList turns a key→value map into a sorted "KEY=value" slice suitable for
// exec.Cmd.Env. Sorted so the result is deterministic.
func EnvList(values map[string]string) []string {
	out := make([]string, 0, len(values))
	for key, value := range values {
		out = append(out, key+"="+value)
	}
	sort.Strings(out)
	return out
}

// Detect names this machine's platform as the drive's bin/ folders do, and
// fails on a platform drives carry no programs for.
func Detect() (string, error) {
	platform := bintree.Platform()
	if !bintree.Supported(platform) {
		return "", fmt.Errorf("unsupported platform: %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return platform, nil
}
