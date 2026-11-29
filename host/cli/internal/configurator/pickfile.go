package configurator

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
)

// systemFilePicker returns a function that shows this computer's own
// open-file dialog and returns the chosen path, or "" when the person
// cancels. A page cannot learn a file's real path from the browser, but the
// server runs on the same desktop. It returns nil where no dialog program
// exists, and the page then asks for the path as text.
func systemFilePicker() func(ctx context.Context, prompt string) (string, error) {
	switch runtime.GOOS {
	case "darwin":
		return func(ctx context.Context, prompt string) (string, error) {
			script := `POSIX path of (choose file with prompt ` + appleScriptString(prompt) + `)`
			return runPicker(exec.CommandContext(ctx, "osascript", "-e", script), "(-128)")
		}
	case "linux":
		if path, err := exec.LookPath("zenity"); err == nil {
			return func(ctx context.Context, prompt string) (string, error) {
				return runPicker(exec.CommandContext(ctx, path, "--file-selection", "--title="+prompt), "")
			}
		}
		if path, err := exec.LookPath("kdialog"); err == nil {
			return func(ctx context.Context, prompt string) (string, error) {
				return runPicker(exec.CommandContext(ctx, path, "--getopenfilename", ".", "--title", prompt), "")
			}
		}
	}
	return nil
}

// runPicker runs a dialog program. Cancelling exits non-zero with nothing
// chosen; osascript also names its cancel code, cancelMark, on stderr.
func runPicker(cmd *exec.Cmd, cancelMark string) (string, error) {
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	chosen := strings.TrimRight(out.String(), "\r\n")
	var exit *exec.ExitError
	if err != nil && errors.As(err, &exit) && chosen == "" && (cancelMark == "" || strings.Contains(stderr.String(), cancelMark)) {
		return "", nil
	}
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	return chosen, nil
}

func appleScriptString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
