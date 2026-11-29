package toolkit

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkronstrom/svalbard/lib/bintree"
)

// RuntimeState is what this computer can tell about a drive's runtime.
type RuntimeState struct {
	Version string `json:"version"` // the Svalbard that installed it; "" before versions were recorded
	Known   bool   `json:"known"`   // this computer carries a runtime to compare with
	Behind  bool   `json:"behind"`  // the drive's runtime for this computer is not the one it carries
}

// runtimeVersionFile records which Svalbard installed a drive's runtime.
const runtimeVersionFile = "version"

// hostRuntimeHash is the SHA-256 of the runtime this binary would install for
// this computer, or false in a development build that carries none.
var hostRuntimeHash = sync.OnceValues(func() (string, bool) {
	data, err := fs.ReadFile(embeddedRuntime, "embedded/"+bintree.Platform()+"/"+runtimeBinaryName)
	if err != nil || len(data) < 1024 {
		return "", false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), true
})

// RuntimeStatus compares the drive's runtime for this computer with the one
// this binary carries. The drive's file is hashed once per size and
// modification time, so looking at a stick again reads nothing large.
func RuntimeStatus(root string) RuntimeState {
	dir := filepath.Join(root, svalbardDir, "runtime")
	var st RuntimeState
	if data, err := os.ReadFile(filepath.Join(dir, runtimeVersionFile)); err == nil {
		st.Version = strings.TrimSpace(string(data))
	}
	want, ok := hostRuntimeHash()
	if !ok {
		return st
	}
	st.Known = true
	have, err := driveRuntimeHash(filepath.Join(dir, bintree.Platform(), runtimeBinaryName))
	st.Behind = err != nil || have != want
	return st
}

type hashedFile struct {
	size    int64
	modTime time.Time
	sum     string
}

var driveHashes sync.Map // path -> hashedFile

func driveRuntimeHash(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if cached, ok := driveHashes.Load(path); ok {
		if c := cached.(hashedFile); c.size == info.Size() && c.modTime.Equal(info.ModTime()) {
			return c.sum, nil
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	driveHashes.Store(path, hashedFile{info.Size(), info.ModTime(), sum})
	return sum, nil
}
