package configurator

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
)

// openAtlas opens the stick's own frontpage through its launcher, which
// starts or reuses the dashboard and opens the browser.
func openAtlas(root string) error {
	m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(m.Realized.Entries, func(e manifest.RealizedEntry) bool { return e.ID == "web-launcher" }) {
		return errors.New("this vault has no atlas; add web-launcher and apply")
	}
	run := filepath.Join(root, "run")
	if _, err := os.Stat(run); err != nil {
		return fmt.Errorf("the vault's launcher is missing: %w", err)
	}
	cmd := exec.Command(run, "launch")
	cmd.Dir = root
	return cmd.Start()
}

// OpenBrowser opens path or URL in the default browser, or with the
// program BROWSER names, as on most Unix systems.
func OpenBrowser(target string) error {
	if program := os.Getenv("BROWSER"); program != "" {
		return exec.Command(program, target).Run()
	}
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	return exec.Command(name, target).Run()
}
