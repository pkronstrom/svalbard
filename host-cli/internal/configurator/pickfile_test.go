package configurator

import (
	"os/exec"
	"testing"
)

func TestRunPickerReadsTheDialogsAnswer(t *testing.T) {
	sh := func(script string) *exec.Cmd { return exec.Command("sh", "-c", script) }

	if got, err := runPicker(sh(`echo "/Users/you/a manual.pdf"`), "(-128)"); err != nil || got != "/Users/you/a manual.pdf" {
		t.Fatalf("chosen: %q %v", got, err)
	}
	if got, err := runPicker(sh(`echo "execution error: User canceled. (-128)" >&2; exit 1`), "(-128)"); err != nil || got != "" {
		t.Fatalf("osascript cancel: %q %v", got, err)
	}
	if got, err := runPicker(sh(`exit 1`), ""); err != nil || got != "" {
		t.Fatalf("zenity cancel: %q %v", got, err)
	}
	if _, err := runPicker(sh(`echo "execution error: Not authorised (-1743)" >&2; exit 1`), "(-128)"); err == nil || err.Error() != "execution error: Not authorised (-1743)" {
		t.Fatalf("a failing dialog must say why, got %v", err)
	}
}
