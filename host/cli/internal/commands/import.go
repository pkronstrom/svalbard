package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/importer"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

// ImportAndMaybeAdd imports a local file into the workspace library, or a
// selected ZIM or GGUF model into the vault's archive or model directory.
// If add is true it also appends the resulting id to the vault manifest's
// desired items list and records a realized entry for it, so plan/apply
// treat the import as reconciled instead of an unknown recipe to download.
func ImportAndMaybeAdd(ctx context.Context, workspace string, source string, outputName string, add bool, vaultRoot string) (string, error) {
	if add {
		var release func()
		var err error
		if ctx, release, err = vaultlock.Lock(ctx, vaultRoot); err != nil {
			return "", err
		}
		defer release()
	}
	target, dir, copyFile := workspace, "library", importer.ImportLocalFile
	switch ext := filepath.Ext(source); {
	case add && strings.EqualFold(ext, ".zim"):
		target, dir, copyFile = vaultRoot, "zim", importer.ImportZIM
	case add && strings.EqualFold(ext, ".gguf"):
		target, dir, copyFile = vaultRoot, "models", importer.ImportModel
	}
	if add {
		m, err := manifest.Load(filepath.Join(vaultRoot, "manifest.yaml"))
		if err != nil {
			return "", err
		}
		id, filename := importer.Destination(source, outputName)
		rel := filepath.Join(dir, filename)
		for _, e := range m.Realized.Entries {
			// strings.EqualFold: exFAT and a default macOS volume ignore
			// letter case, so X.ZIM would replace an installed x.zim.
			if e.ID != id && strings.EqualFold(filepath.Clean(e.RelativePath), rel) {
				return "", fmt.Errorf("%s already holds %s on this vault; pick another name with --name", rel, e.ID)
			}
		}
	}
	id, destPath, err := copyFile(target, source, outputName)
	if err != nil {
		return "", err
	}

	if add {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		mPath := filepath.Join(vaultRoot, "manifest.yaml")
		m, err := manifest.Load(mPath)
		if err != nil {
			return "", err
		}
		if err := AddItems(&m, []string{id}); err != nil {
			return "", err
		}

		info, err := os.Stat(destPath)
		if err != nil {
			return "", fmt.Errorf("stat imported file: %w", err)
		}
		rel, err := filepath.Rel(target, destPath)
		if err != nil {
			return "", err
		}
		upsertRealized(&m, manifest.RealizedEntry{
			ID:             id,
			Type:           strings.TrimPrefix(filepath.Ext(destPath), "."),
			Filename:       filepath.Base(destPath),
			RelativePath:   rel,
			SizeBytes:      info.Size(),
			SourceStrategy: "local",
		})

		if err := manifest.Save(mPath, m); err != nil {
			return "", err
		}
	}

	return id, nil
}

// upsertRealized replaces any realized entries sharing an id with the given
// entries, then appends them.
func upsertRealized(m *manifest.Manifest, entries ...manifest.RealizedEntry) {
	replaced := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		replaced[e.ID] = struct{}{}
	}
	kept := m.Realized.Entries[:0]
	for _, e := range m.Realized.Entries {
		if _, ok := replaced[e.ID]; !ok {
			kept = append(kept, e)
		}
	}
	m.Realized.Entries = append(kept, entries...)
}
