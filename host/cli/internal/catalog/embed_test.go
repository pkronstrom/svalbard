package catalog

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestBuilderFilesFolderAndFile(t *testing.T) {
	builders := fstest.MapFS{
		"editor/package.json":  {Data: []byte("{}")},
		"editor/src/main.mjs":  {Data: []byte("main")},
		"editor/css/style.css": {Data: []byte("css")},
		"script.py":            {Data: []byte("print()")},
	}
	folder, err := builderFilesFrom(builders, "editor")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := listFiles(t, folder), []string{"css/style.css", "package.json", "src/main.mjs"}; !slices.Equal(got, want) {
		t.Errorf("folder files = %v, want %v", got, want)
	}

	// The real embedded catalog: a single-file builder becomes a one-file FS.
	file, err := BuilderFiles("web-video-zim.py")
	if err != nil {
		t.Fatal(err)
	}
	if got := listFiles(t, file); !slices.Equal(got, []string{"web-video-zim.py"}) {
		t.Errorf("file builder files = %v, want [web-video-zim.py]", got)
	}
	script, err := BuilderScript("web-video-zim.py")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := fs.ReadFile(file, "web-video-zim.py"); err != nil || string(data) != string(script) {
		t.Errorf("file builder content differs from BuilderScript: %v", err)
	}

	for _, name := range []string{"nope", ".", "../presets", "editor/src"} {
		if _, err := builderFilesFrom(builders, name); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("builderFilesFrom(%q) error = %v, want one naming the builder", name, err)
		}
	}
	if _, err := BuilderFiles("nope"); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("BuilderFiles(nope) error = %v, want one naming the builder", err)
	}
}

func listFiles(t *testing.T, fsys fs.FS) []string {
	t.Helper()
	var files []string
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
