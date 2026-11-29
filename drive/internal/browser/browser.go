package browser

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// fromEnv is the program named by BROWSER, as on most Unix systems, given
// target. Tests and other desktops use it to choose what opens pages.
func fromEnv(target string) *exec.Cmd {
	if program := os.Getenv("BROWSER"); program != "" {
		return exec.Command(program, target)
	}
	return nil
}

func Open(url string) error {
	if cmd := fromEnv(url); cmd != nil {
		return cmd.Start()
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	default:
		return fmt.Errorf("unsupported platform for browser open: %s", runtime.GOOS)
	}
	return cmd.Start()
}

// OpenFile opens a local HTML browser handoff and catches immediate opener
// errors. On Linux an opener can stay attached to a healthy browser.
func OpenFile(path string) error {
	cmd := fromEnv(path)
	switch {
	case cmd != nil:
	case runtime.GOOS == "darwin":
		// An editor may own .html even when a browser owns HTTP.
		script := `ObjC.import("AppKit"); ObjC.unwrap($.NSWorkspace.sharedWorkspace.URLForApplicationToOpenURL($.NSURL.URLWithString("http://127.0.0.1")).path)`
		app, err := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", script).Output()
		if err != nil || strings.TrimSpace(string(app)) == "" {
			return fmt.Errorf("could not locate the default HTTP browser")
		}
		cmd = exec.Command("/usr/bin/open", "-a", strings.TrimSpace(string(app)), path)
	case runtime.GOOS == "linux":
		cmd = exec.Command("xdg-open", path)
	default:
		return fmt.Errorf("unsupported browser platform %s", runtime.GOOS)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Second):
		return nil
	}
}
