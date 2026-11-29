package bintree

import (
	"archive/tar"
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractWritesFilesAndDirsInsideDest(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "download") // no suffix: the caller names the format
	writeTarGz(t, archive, []entry{
		{name: "pkg/", flag: tar.TypeDir},
		{name: "pkg/run", body: "#!/bin/sh\n", mode: 0o700},
		{name: "../escape", body: "x"},
		{name: "pkg/link", link: "run", flag: tar.TypeSymlink},
	})
	dest := filepath.Join(dir, "out")
	if err := Extract(archive, "tar.gz", dest); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dest, "pkg", "run"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o744 {
		t.Errorf("mode = %v, want the archive's mode made readable (0744)", info.Mode().Perm())
	}
	if _, err := os.Lstat(filepath.Join(dir, "escape")); !os.IsNotExist(err) {
		t.Errorf("an entry outside dest was written: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "pkg", "link")); !os.IsNotExist(err) {
		t.Errorf("a link was written: %v", err)
	}
}

func TestExtractReadsZip(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "a.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("docs/readme.txt")
	io.WriteString(w, "hello")
	zw.Close()
	f.Close()

	if got := Format(archive); got != "zip" {
		t.Fatalf("Format = %q", got)
	}
	dest := filepath.Join(dir, "out")
	if err := Extract(archive, Format(archive), dest); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "docs", "readme.txt")); err != nil || string(data) != "hello" {
		t.Fatalf("readme = %q, %v", data, err)
	}
}

func TestWalkFilesVisitsRegularFilesOnly(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "a.tgz")
	writeTarGz(t, archive, []entry{
		{name: "d/", flag: tar.TypeDir},
		{name: "d/a", body: "A"},
		{name: "d/l", link: "a", flag: tar.TypeSymlink},
	})
	var names []string
	err := WalkFiles(archive, Format(archive), func(name string, r io.Reader, _ os.FileMode) error {
		data, _ := io.ReadAll(r)
		names = append(names, name+"="+string(data))
		return nil
	})
	if err != nil || len(names) != 1 || names[0] != "d/a=A" {
		t.Fatalf("WalkFiles = %v, %v", names, err)
	}
}

func TestFormatNamesTheSuffix(t *testing.T) {
	for name, want := range map[string]string{
		"a.zip": "zip", "a.tar.gz": "tar.gz", "a.tgz": "tar.gz", "a.tar.bz2": "tar.bz2", "a.gz": "", "a": "",
	} {
		if got := Format(name); got != want {
			t.Errorf("Format(%q) = %q, want %q", name, got, want)
		}
	}
}
