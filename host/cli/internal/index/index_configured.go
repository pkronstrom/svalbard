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
	"github.com/pkronstrom/svalbard/host/cli/internal/videotext"
)

var (
	runConfiguredKeyword  = indexVaultUnlocked
	runConfiguredSemantic = indexSemanticUnlocked
	runSettingsSemantic   = indexSemanticConfiguredUnlocked
	speechAvailable       = func(ctx context.Context) error { _, err := videotext.Available(ctx); return err }
)

// Configured is the indexing a vault's manifest asks for after a change.
type Configured struct {
	KeywordOff bool                   // index_strategy "none": build nothing
	Settings   manifest.IndexSettings // the opt-in stages and their exclusions
	Owners     Owners                 // who owns each source, for the exclusions
	ModelID    string                 // the embedding recipe meaning search uses
	ModelFile  string                 // its GGUF on the vault, "" when it is not installed
	// legacy runs meaning search the way index_strategy did before the
	// index block: everything, or the selection last recorded.
	legacy bool
}

// DefaultEmbeddingModel is the embedding recipe meaning search uses unless a
// person picks another.
const DefaultEmbeddingModel = "embeddinggemma-2"

// ConfiguredFrom reads a vault's indexing choice from its manifest. The
// chosen model, or the default, is resolved to its file on the vault, so a
// change back to the default is a change of model, not a reuse of the last.
func ConfiguredFrom(m manifest.Manifest) Configured {
	c := Configured{KeywordOff: m.Desired.Options.KeywordOff(), Settings: m.Desired.Options.IndexSettings(), Owners: OwnersFrom(m.Realized.Entries)}
	c.legacy = m.Desired.Options.Index == nil
	if c.ModelID = c.Settings.Model; c.ModelID == "" {
		c.ModelID = DefaultEmbeddingModel
	}
	for _, e := range m.Realized.Entries {
		if e.ID == c.ModelID && e.Type == "gguf-embed" {
			c.ModelFile = e.Filename
		}
	}
	return c
}

// configuredFromStrategy is the choice an index_strategy value alone makes.
func configuredFromStrategy(strategy string) (Configured, error) {
	switch strings.ToLower(strings.TrimSpace(strategy)) {
	case "", "full-text", "keyword":
		return Configured{legacy: true}, nil
	case "none":
		return Configured{KeywordOff: true, legacy: true}, nil
	case "semantic", "full":
		return Configured{Settings: manifest.IndexSettings{Meaning: true}, legacy: true}, nil
	}
	return Configured{}, fmt.Errorf("unknown index strategy %q", strategy)
}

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
	c, err := configuredFromStrategy(strategy)
	if err != nil {
		return err
	}
	return RunConfigured(ctx, root, c, w, keywordProgress, semanticProgress, videos)
}

// RunConfigured runs keyword indexing, then video speech, then meaning
// search, as c asks, holding one writer lock across the stages. Explicit
// video options (the CLI's flags) take the place of the speech setting.
func RunConfigured(ctx context.Context, root string, c Configured, w io.Writer, keywordProgress func(IndexProgress), semanticProgress func(SemanticProgress), videos VideoIndexOptions) error {
	if err := videos.Validate(); err != nil {
		return err
	}
	if !videos.Enabled() && c.Settings.Speech {
		if err := speechAvailable(ctx); err != nil {
			// Speech is an opt-in extra: a computer without Docker still
			// gets its keyword and meaning search.
			fmt.Fprintf(w, "Video speech skipped: %v\n", err)
		} else {
			exclude, owners := c.Settings.SpeechExclude, c.Owners
			videos = VideoIndexOptions{Mode: "transcribe", Skip: func(source string) bool { return owners.Excluded(source, exclude) }}
		}
	}
	if c.KeywordOff && !videos.Enabled() {
		return nil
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
	if c.KeywordOff {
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
	if !c.Settings.Meaning {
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
	if c.legacy {
		err = runConfiguredSemantic(ctx, root, false, w, semanticProgress)
	} else if c.ModelFile == "" {
		// The keyword index stands; only meaning search waits for its model.
		return fmt.Errorf("meaning search needs the embedding model %s on the vault; add it and synchronize again", c.ModelID)
	} else {
		err = runSettingsSemantic(ctx, root, w, semanticProgress, c.Settings.Exclude, c.Owners, c.ModelFile)
	}
	if errors.Is(err, errNothingSelected) {
		fmt.Fprintln(w, "Meaning search: every source is left out, so nothing was embedded.")
		return nil
	}
	if err != nil {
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
