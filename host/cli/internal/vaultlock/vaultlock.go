// Package vaultlock holds the change lock every command that changes a
// vault takes, so that one change runs at a time.
package vaultlock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// ErrBusy reports that another process holds a vault's change lock.
var ErrBusy = errors.New("another Svalbard window is changing this vault")

// vaultLockKey marks a context that already holds the change lock of the
// vault whose canonical root it names.
type vaultLockKey string

// Lock takes the vault's change lock, which every command that changes
// the vault holds so that one change runs at a time. The returned context
// carries the lock: a nested Lock with it for the same vault returns it
// with a release that does nothing. Callers must call release on every path.
func Lock(ctx context.Context, root string) (context.Context, func(), error) {
	canonical, err := canonicalRoot(root)
	if err != nil {
		return nil, nil, err
	}
	key := vaultLockKey(canonical)
	if held, _ := ctx.Value(key).(bool); held {
		return ctx, func() {}, nil
	}
	dataDir := filepath.Join(canonical, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, nil, fmt.Errorf("creating vault lock directory: %w", err)
	}
	file, err := os.OpenFile(filepath.Join(dataDir, "change.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("opening vault change lock: %w", err)
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, nil, ErrBusy
		}
		return nil, nil, fmt.Errorf("taking vault change lock: %w", err)
	}
	return context.WithValue(ctx, key, true), func() {
		_ = unix.Flock(int(file.Fd()), unix.LOCK_UN)
		_ = file.Close()
	}, nil
}

// canonicalRoot names a vault the same way however its path was spelled.
func canonicalRoot(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}
