package builder

import (
	"bytes"
	"os/exec"
	"testing"
	"time"
)

// A command that succeeded is done even when a process it left behind keeps
// its output open, as the docker client's helpers can; a failure still fails.
func TestRunDockerAcceptsSuccessWithOutputHeldOpen(t *testing.T) {
	for _, tc := range []struct {
		script string
		ok     bool
	}{{"sleep 3 & exit 0", true}, {"sleep 3 & exit 3", false}} {
		cmd := exec.Command("sh", "-c", tc.script)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.WaitDelay = 100 * time.Millisecond
		if err := RunDocker(cmd); (err == nil) != tc.ok {
			t.Errorf("%q: err = %v, want ok=%v", tc.script, err, tc.ok)
		}
	}
}
