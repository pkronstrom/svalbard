// The stick's single-instance dashboard. The private Unix socket, lock and
// browser handoff live in the shared launcher module: only the owning user
// can reach them, and clients never identify servers by TCP port or PID.
// This file keys the instance by vault directory and runs the dashboard.
package frontpage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkronstrom/svalbard/drive/internal/config"
	"github.com/pkronstrom/svalbard/lib/launcher"
)

// pathsFor names the launch instance of the vault at root. Finder and
// Terminal can name the same directory with different Unicode normalization
// or letter case; device and inode identify the actual vault.
func pathsFor(root string) (launcher.Instance, error) {
	key, err := launcher.DirectoryKey(root)
	if err != nil {
		return launcher.Instance{}, err
	}
	return launcher.New("svalbard-desktop", key)
}

// Launch uses the installed executable, even when the caller is in another
// vault. The child inherits the locked file description across exec/setsid.
func Launch(root string, args []string, out io.Writer, open func(string) error) error {
	p, err := pathsFor(root)
	if err != nil {
		return err
	}
	command := "open"
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--no-open":
		command = "status"
	case len(args) == 2 && args[0] == "--at" && validRoute(args[1]):
		// The page opens at this route, such as maps.
		command = "open " + args[1]
	case len(args) == 1 && (args[0] == "stop" || args[0] == "status"):
		reply, err := p.Request(args[0])
		if err != nil {
			if launcher.NotRunning(err) {
				fmt.Fprintln(out, "No managed dashboard is running for this vault.")
				return nil
			}
			return err
		}
		if args[0] == "stop" {
			// A server holds the lock until its workers, databases and listeners
			// close. Fixed sleeps and stale PID files cannot prove that.
			if err := p.WaitReleased(15 * time.Second); err != nil {
				return err
			}
			fmt.Fprintln(out, "Managed dashboard stopped.")
		} else {
			fmt.Fprintln(out, reply.URL)
		}
		return nil
	default:
		return fmt.Errorf("usage: ./run launch [--no-open | --at <route> | status | stop]")
	}
	if _, err := os.Stat(filepath.Join(root, ".svalbard", "web-launcher.zip")); err != nil {
		return fmt.Errorf("dashboard assets unavailable. Add web-launcher and apply it to this vault: %w", err)
	}
	lock, free, err := p.TryLock()
	if err != nil {
		return err
	}
	var childDone <-chan error
	var child *os.Process
	if free {
		exe, exeErr := os.Executable()
		if exeErr != nil {
			lock.Close()
			return exeErr
		}
		// Run from a copy on this computer, so a sleep or a replug that
		// remounts the vault cannot take the server's own program away.
		program, copyErr := p.HostCopy(exe)
		if copyErr != nil {
			p.Record("Running from the vault; the copy on this computer failed: " + copyErr.Error())
			program = exe
		}
		child, childDone, err = p.StartDetached(program, []string{"launch", "--serve"}, []string{"DRIVE_ROOT=" + root}, lock)
		lock.Close()
		if err != nil {
			return err
		}
	}
	// A failed first launch must never leave an unready detached child
	// holding the drive. A caller joining a peer owns none.
	reply, err := p.Join(command, child, childDone, 12*time.Second)
	if child == nil && errors.Is(err, os.ErrDeadlineExceeded) {
		return fmt.Errorf("an earlier Svalbard for this vault is running but not answering. Quit it with: pkill -f '%s', then launch again. Log: %s", p.ProgramDir(), p.Log)
	}
	if err != nil {
		return fmt.Errorf("dashboard: %w", err)
	}
	if strings.HasPrefix(command, "open") {
		if err := open(reply.File); err != nil {
			p.Record("Browser opener failed: " + err.Error())
			return fmt.Errorf("open %s in your browser or retry the launcher. Browser error: %w. Log: %s", reply.URL, err, p.Log)
		}
	}
	fmt.Fprintln(out, reply.URL)
	return nil
}

func ServeDesktop(ctx context.Context, root string, cfg config.RuntimeConfig) error {
	p, err := pathsFor(root)
	if err != nil {
		return err
	}
	inherited, err := p.VerifyInherited()
	if err != nil {
		return fmt.Errorf("%w; use ./run launch", err)
	}
	defer inherited.Close()
	// Before the lock closes, so no launch is writing a new copy meanwhile.
	defer p.RemoveHostCopy()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go watchVault(ctx, root, 5*time.Second, func() {
		p.Record("The vault was unmounted or replaced; closing.")
		cancel()
		// Work stuck on the vault's revoked files must not keep the lock.
		time.AfterFunc(15*time.Second, func() { os.Exit(1) })
	})
	return runDashboard(ctx, io.Discard, root, cfg, nil, newDesktopSession(p, false))
}

// desktopSession is the dashboard's control socket and browser handoff. A
// foreground session also keeps the terminal that started it.
type desktopSession struct {
	*launcher.Session
	foreground bool
}

func newDesktopSession(p launcher.Instance, foreground bool) *desktopSession {
	return &desktopSession{launcher.NewSession(p, "svalbard-terminal-key", "Open dashboard"), foreground}
}

// Foreground keeps the terminal workflow and shares instance ownership with
// the desktop entry. The process that started the server retains its lifetime.
func Foreground(ctx context.Context, out io.Writer, root string, cfg config.RuntimeConfig, open func(string) error) error {
	p, err := pathsFor(root)
	if err != nil {
		return err
	}
	lock, free, err := p.TryLock()
	if err != nil {
		return err
	}
	if !free {
		args := []string{"--no-open"}
		if open != nil {
			args = nil
		}
		return Launch(root, args, out, open)
	}
	defer lock.Close()
	return runDashboard(ctx, out, root, cfg, open, newDesktopSession(p, true))
}

// watchVault calls gone once root is unmounted or replaced by another
// directory at the same path. A vault that cannot be checked, such as one
// busy remounting, is not gone.
func watchVault(ctx context.Context, root string, every time.Duration, gone func()) {
	original, err := os.Stat(root)
	if err != nil {
		return
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		current, err := os.Stat(root)
		if errors.Is(err, os.ErrNotExist) || (err == nil && !os.SameFile(original, current)) {
			gone()
			return
		}
	}
}

// validRoute matches the launcher's route names: one lowercase word.
func validRoute(route string) bool {
	if len(route) == 0 || len(route) > 16 {
		return false
	}
	for _, c := range route {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}
