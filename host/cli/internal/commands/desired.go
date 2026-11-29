package commands

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

// ErrNoChange is returned by an EditDesired edit that leaves the manifest as
// it was, so nothing is written.
var ErrNoChange = errors.New("nothing to change")

// EditDesired loads the vault's manifest under its change lock, lets edit
// change it, and saves the result. It returns the manifest as saved, or as
// loaded when edit returns ErrNoChange, which EditDesired passes on.
func EditDesired(ctx context.Context, root string, edit func(m *manifest.Manifest) error) (manifest.Manifest, error) {
	_, release, err := vaultlock.Lock(ctx, root)
	if err != nil {
		return manifest.Manifest{}, err
	}
	defer release()
	path := filepath.Join(root, "manifest.yaml")
	m, err := manifest.Load(path)
	if err != nil {
		return manifest.Manifest{}, err
	}
	if err := edit(&m); err != nil {
		if errors.Is(err, ErrNoChange) {
			// edit may have changed m before deciding against it.
			loaded, loadErr := manifest.Load(path)
			if loadErr != nil {
				return manifest.Manifest{}, loadErr
			}
			return loaded, err
		}
		return m, err
	}
	return m, manifest.Save(path, m)
}
