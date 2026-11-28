package catalog

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

//go:embed embedded/recipes embedded/presets
var embeddedData embed.FS

//go:embed testdata/recipes/*.yaml testdata/presets/*.yaml
var testData embed.FS

func loadCatalogFromSubFS(data fs.FS, recipesDir, presetsDir string) (*Catalog, error) {
	recipesFS, err := fs.Sub(data, recipesDir)
	if err != nil {
		return nil, fmt.Errorf("sub-fs for %s: %w", recipesDir, err)
	}
	presetsFS, err := fs.Sub(data, presetsDir)
	if err != nil {
		return nil, fmt.Errorf("sub-fs for %s: %w", presetsDir, err)
	}
	return LoadFromFS(recipesFS, presetsFS)
}

// NewTestCatalog creates a Catalog loaded from the embedded test fixtures.
// It calls t.Fatal on any error.
func NewTestCatalog(t *testing.T) *Catalog {
	t.Helper()

	cat, err := loadCatalogFromSubFS(testData, "testdata/recipes", "testdata/presets")
	if err != nil {
		t.Fatalf("loading test catalog: %v", err)
	}
	return cat
}

// NewEmbeddedCatalog creates a Catalog from the embedded real catalog without
// requiring a *testing.T. This is the binary-friendly entry point and should
// be preferred by LoadCatalog.
func NewEmbeddedCatalog() (*Catalog, error) {
	return loadCatalogFromSubFS(embeddedData, "embedded/recipes", "embedded/presets")
}

// NewDefaultCatalog loads recipes and presets from the repository root.
// This only works during development (go run/go test) — compiled binaries
// should use NewEmbeddedCatalog or provide catalog paths via flags.
// It locates the repo root relative to this source file using runtime.Caller,
// which will fail in compiled binaries.
// devRepoRoot returns the repository root by walking up from this source file.
// Only works during development (go run/go test), not in compiled binaries.
func devRepoRoot() (string, error) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("cannot determine source file path")
	}
	// thisFile is .../host-cli/internal/catalog/*.go — repo root is three dirs up.
	return filepath.Join(filepath.Dir(thisFile), "..", "..", ".."), nil
}

func NewDefaultCatalog() (*Catalog, error) {
	repoRoot, err := devRepoRoot()
	if err != nil {
		return nil, err
	}

	recipesFS := os.DirFS(filepath.Join(repoRoot, "recipes"))
	presetsFS := os.DirFS(filepath.Join(repoRoot, "presets"))

	return LoadFromFS(recipesFS, presetsFS)
}

// NewCatalogFromPaths loads recipes and presets from explicit directory paths.
// Use this when the caller knows where the catalog data lives on disk (e.g.
// via a --catalog CLI flag).
func NewCatalogFromPaths(recipesDir, presetsDir string) (*Catalog, error) {
	recipesFS := os.DirFS(recipesDir)
	presetsFS := os.DirFS(presetsDir)
	return LoadFromFS(recipesFS, presetsFS)
}

// LoadCatalog prefers the embedded real catalog and falls back to the repo
// root during development if the embedded assets are unavailable. User
// recipes from UserRecipeDirs and then user presets from UserPresetDirs are
// layered on top, so a user preset can list a user recipe; invalid files are
// skipped and listed by SkippedUserRecipes and SkippedUserPresets for the
// caller to report.
func LoadCatalog() (*Catalog, error) {
	cat, err := NewEmbeddedCatalog()
	if err != nil {
		var fallbackErr error
		cat, fallbackErr = NewDefaultCatalog()
		if fallbackErr != nil {
			return nil, fmt.Errorf("embedded catalog: %w; default catalog: %v", err, fallbackErr)
		}
	}
	cat.LoadUserRecipes(UserRecipeDirs()...)
	cat.LoadUserPresets(UserPresetDirs()...)
	return cat, nil
}

// BuilderScript returns an embedded builder script from recipes/builders.
// Builders ship inside the binary so they can be mounted into the tools
// container without needing the source repo on disk.
func BuilderScript(name string) ([]byte, error) {
	return embeddedData.ReadFile("embedded/recipes/builders/" + name)
}

// BuilderFiles returns a builder from recipes/builders as a file system the
// pipeline copies into a build's workdir: the folder's contents when the
// builder is a folder, or a one-file FS holding it when it is a single file.
func BuilderFiles(name string) (fs.FS, error) {
	builders, err := fs.Sub(embeddedData, "embedded/recipes/builders")
	if err != nil {
		return nil, err
	}
	return builderFilesFrom(builders, name)
}

func builderFilesFrom(builders fs.FS, name string) (fs.FS, error) {
	if !fs.ValidPath(name) || name == "." || strings.Contains(name, "/") {
		return nil, fmt.Errorf("builder %q: not a builder name", name)
	}
	info, err := fs.Stat(builders, name)
	if err != nil {
		return nil, fmt.Errorf("builder %q: %w", name, err)
	}
	if info.IsDir() {
		return fs.Sub(builders, name)
	}
	return singleFile{FS: builders, name: name}, nil
}

// singleFile shows one file of an FS and nothing else, so a single-file
// builder copies as a one-file tree.
type singleFile struct {
	fs.FS
	name string
}

func (s singleFile) Open(name string) (fs.File, error) {
	if name != "." && name != s.name {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return s.FS.Open(name)
}

func (s singleFile) ReadDir(name string) ([]fs.DirEntry, error) {
	if name != "." {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	info, err := fs.Stat(s.FS, s.name)
	if err != nil {
		return nil, err
	}
	return []fs.DirEntry{fs.FileInfoToDirEntry(info)}, nil
}
