package bintree

import (
	"io"
	"os"
	"strings"
)

// Format names an archive's format from its file name: "zip", "tar.gz" or
// "tar.bz2", or "" when the name does not say (a bare .gz is one program).
func Format(name string) string {
	switch {
	case strings.HasSuffix(name, ".zip"):
		return "zip"
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		return "tar.gz"
	case strings.HasSuffix(name, ".tar.bz2"):
		return "tar.bz2"
	}
	return ""
}

// WalkFiles calls file for each regular file in the archive, in archive
// order. Directories and links are skipped.
func WalkFiles(archive, format string, file func(name string, r io.Reader, mode os.FileMode) error) error {
	_, err := walkArchiveAs(archive, format, file, func(string) error { return nil })
	return err
}

// Extract writes the archive's directories and regular files under dest,
// each file readable by everyone. Links and entries whose names would land
// outside dest are skipped. Unlike Unpack it writes in place and keeps no
// link: it is for build inputs, not programs.
func Extract(archive, format, dest string) error {
	file := func(name string, r io.Reader, mode os.FileMode) error {
		target, ok := entryPath(dest, name)
		if !ok {
			return nil
		}
		return writeFile(target, r, mode.Perm()|0o644)
	}
	dir := func(name string) error {
		target, ok := entryPath(dest, name)
		if !ok {
			return nil
		}
		return os.MkdirAll(target, 0o755)
	}
	_, err := walkArchiveAs(archive, format, file, dir)
	return err
}
