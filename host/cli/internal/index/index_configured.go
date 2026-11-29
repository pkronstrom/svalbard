package index

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

var (
	runConfiguredKeyword  = indexVaultUnlocked
	runConfiguredSemantic = indexSemanticUnlocked
)

// RunConfiguredIndex runs the manifest-selected indexing strategy after a
// durable apply. It owns one writer lock across keyword and semantic stages.
func RunConfiguredIndex(ctx context.Context, root, strategy string, w io.Writer, keywordProgress func(IndexProgress), semanticProgress func(SemanticProgress)) error {
	return RunConfiguredIndexWithVideos(ctx, root, strategy, w, keywordProgress, semanticProgress, VideoIndexOptions{})
}

// RunConfiguredIndexWithVideos includes an explicit video pass between keyword
// indexing and embedding so a full index can include the new timed passages.
func RunConfiguredIndexWithVideos(ctx context.Context, root, strategy string, w io.Writer, keywordProgress func(IndexProgress), semanticProgress func(SemanticProgress), videos VideoIndexOptions) error {
	if err := videos.Validate(); err != nil {
		return err
	}
	strategy = strings.ToLower(strings.TrimSpace(strategy))
	switch strategy {
	case "", "full-text", "keyword":
		strategy = "keyword"
	case "none":
		if !videos.Enabled() {
			return nil
		}
	case "semantic", "full":
	default:
		return fmt.Errorf("unknown index strategy %q", strategy)
	}
	ctx, releaseVault, err := vaultlock.Lock(ctx, root)
	if err != nil {
		return err
	}
	defer releaseVault()
	if err := ctx.Err(); err != nil {
		return err
	}
	release, err := acquireIndexWriterLock(root)
	if err != nil {
		return err
	}
	defer release()
	if strategy == "none" {
		return indexVideoTranscriptsUnlocked(ctx, root, videos, w)
	}
	// A fresh tools-only vault has no archive directory, no documents (books,
	// skills or library quickstarts) and no search database, and gets none.
	// Existing indexes and recorded archives or documents still require a
	// readable source directory, so a missing mount/directory cannot silently
	// prune their data.
	if _, dbErr := os.Stat(filepath.Join(root, "data", "search.db")); os.IsNotExist(dbErr) && !HasSearchSources(root) {
		if videos.Enabled() {
			return indexVideoTranscriptsUnlocked(ctx, root, videos, w)
		}
		fmt.Fprintln(w, "No ZIM archives or documents to index.")
		return ctx.Err()
	}
	if err := runConfiguredKeyword(ctx, root, false, w, keywordProgress); err != nil {
		return err
	}
	if videos.Enabled() {
		if err := indexVideoTranscriptsUnlocked(ctx, root, videos, w); err != nil {
			return err
		}
	}
	if strategy != "semantic" && strategy != "full" {
		return nil
	}
	// The keyword stage has just accepted the source directories, so a
	// missing one here is an empty one.
	files, err := ScanZIMFiles(root)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	documents, err := ScanDocuments(root)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(files) == 0 && len(documents) == 0 {
		return nil
	}
	if err := runConfiguredSemantic(ctx, root, false, w, semanticProgress); err != nil {
		return fmt.Errorf("semantic indexing after keyword indexing: %w", err)
	}
	return nil
}

// HasSearchSources reports whether the vault holds anything a search index
// is built from: ZIM archives or documents (books, skills or library
// quickstarts). It answers yes whenever it cannot tell, so a missing mount
// or an older manifest is never taken for an empty vault.
func HasSearchSources(root string) bool {
	if _, err := os.Stat(filepath.Join(root, "zim")); !os.IsNotExist(err) {
		return true
	}
	m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if err != nil || m.Version != 2 {
		return true
	}
	for _, entry := range m.Realized.Entries {
		// The trailing slash lets an entry that is a folder (skills/skills-core)
		// count like one that is a file below it.
		if entry.Type == "zim" || IsDocumentSource(filepath.ToSlash(entry.RelativePath)+"/") {
			return true
		}
	}
	documents, _ := ScanDocuments(root)
	return len(documents) > 0
}
