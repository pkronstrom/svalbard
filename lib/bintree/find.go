package bintree

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// Find returns the path of the program name for platform on the drive at
// driveRoot, unpacking an archive in bin/ into <archive>.unpacked when no
// tree holds it yet. It never looks at another platform's directory, and
// never unpacks into bin/<platform>/ itself.
//
// A tree in <archive>.unpacked is the current layout and wins over the flat
// tree an older drive runtime unpacked beside the archive, and over a
// bin/<platform>/<name>/ directory: lexical order would otherwise pick
// llama-b12359/ before llama-b12359-bin-macos-arm64.tar.gz.unpacked/.
func Find(name, driveRoot, platform string) (string, error) {
	dirs := []string{
		filepath.Join(driveRoot, "bin", platform, name),
		filepath.Join(driveRoot, "bin", platform),
		filepath.Join(driveRoot, "bin", name),
		filepath.Join(driveRoot, "bin"),
	}
	for _, dir := range dirs {
		if found, ok := findInUnpacked(dir, name); ok {
			return found, nil
		}
	}
	var unpackErr error
	for _, dir := range dirs {
		found, err := findInDir(name, dir)
		if err == nil {
			return found, nil
		}
		if unpackErr == nil && !errors.Is(err, errNotFound) {
			unpackErr = err
		}
	}
	if unpackErr != nil {
		// An archive that holds it could not be unpacked; say why.
		return "", fmt.Errorf("%s not found: %w", name, unpackErr)
	}
	return "", fmt.Errorf("%s %w", name, errNotFound)
}

var errNotFound = errors.New("not found")

// cachedTree is where an archive on a drive that cannot be written is
// unpacked instead: this computer's cache, keyed by the archive's path, size
// and modification time, so a changed archive gets a tree of its own.
func cachedTree(archive string) (string, bool) {
	info, err := os.Stat(archive)
	if err != nil {
		return "", false
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", false
	}
	abs, _ := filepath.Abs(archive)
	key := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d", abs, info.Size(), info.ModTime().UnixNano()))
	return filepath.Join(cache, "svalbard", "unpacked", hex.EncodeToString(key[:8]), filepath.Base(archive)+UnpackedSuffix), true
}

// readOnly reports whether err is a write the drive refused.
func readOnly(err error) bool {
	return errors.Is(err, syscall.EROFS) || errors.Is(err, fs.ErrPermission)
}

// archivesIn lists the archives in dir, without macOS's ._ companions (on an
// exFAT stick a "._name" file sits beside each file, with the archive's
// suffix and none of its content).
func archivesIn(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var archives []string
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), "._") {
			continue
		}
		archives = append(archives, entry.Name())
	}
	sort.Strings(archives)
	return archives
}

func findInUnpacked(dir, name string) (string, bool) {
	for _, entry := range archivesIn(dir) {
		if !hasTree(entry) {
			continue
		}
		trees := []string{UnpackedDir(filepath.Join(dir, entry))}
		if cached, ok := cachedTree(filepath.Join(dir, entry)); ok {
			trees = append(trees, cached)
		}
		for _, unpacked := range trees {
			if info, err := os.Stat(unpacked); err != nil || !info.IsDir() {
				continue
			}
			if found, err := findMatchingBinary(unpacked, name); err == nil {
				return found, true
			}
		}
	}
	return "", false
}

// findInDir finds name in dir as it is (a bare program, or an older flat
// tree), and otherwise unpacks the archives in dir that have no tree yet and
// looks again. An archive that cannot be unpacked does not keep the others
// from being tried.
func findInDir(name, dir string) (string, error) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s %w in %s", name, errNotFound, dir)
	}
	if found, err := findMatchingBinary(dir, name); err == nil {
		return found, nil
	}

	var firstErr error
	for _, entry := range archivesIn(dir) {
		path := filepath.Join(dir, entry)
		var err error
		switch {
		case IsArchive(entry):
			if _, statErr := os.Stat(UnpackedDir(path)); statErr == nil {
				continue
			}
			_, err = Unpack(path)
			if cached, ok := cachedTree(path); readOnly(err) && ok {
				err = os.MkdirAll(filepath.Dir(cached), 0o755)
				if err == nil {
					_, err = unpackInto(path, cached)
				}
			}
		case isBareGz(entry) && bareGzFor(entry, name):
			err = extractBareGz(path, UnpackedDir(path), name)
			if cached, ok := cachedTree(path); readOnly(err) && ok {
				err = extractBareGz(path, cached, name)
			}
		default:
			continue
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if found, ok := findInUnpacked(dir, name); ok {
		return found, nil
	}
	if found, err := findMatchingBinary(dir, name); err == nil {
		return found, nil
	}
	if firstErr != nil {
		return "", firstErr
	}
	return "", fmt.Errorf("%s %w in %s", name, errNotFound, dir)
}

// isBareGz reports whether name is one gzipped program rather than an archive.
func isBareGz(name string) bool {
	return strings.HasSuffix(name, ".gz") && !IsArchive(name)
}

// hasTree reports whether the drive runtime unpacks a file of this name into
// <name>.unpacked: an archive's tree, or a bare .gz's one program.
func hasTree(name string) bool { return IsArchive(name) || isBareGz(name) }

// bareGzFor reports whether a bare .gz is the program name. It is unpacked
// under the name asked for, so only its own name may unpack it:
// chisel_1.12.0_linux_arm64.gz is chisel, never kiwix-serve.
func bareGzFor(filename, name string) bool {
	rest, ok := strings.CutPrefix(filename, name)
	return ok && rest != "" && strings.ContainsRune("_-.", rune(rest[0]))
}

func extractBareGz(archivePath, destDir, toolName string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	gzr, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gzr.Close()
	// Unpacked beside its name and renamed only when whole: a program cut
	// short would be found and run by every later lookup.
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(destDir, "."+toolName+".*.partial")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, gzr)
	// On FAT and exFAT the mount sets the mode, and Linux refuses a chmod.
	_ = tmp.Chmod(0o755)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(destDir, toolName))
}

// findMatchingBinary walks dir for an executable named name, preferring one
// nested in a tree over one directly in dir. The walk of bin/ skips the
// platform directories (a Linux run must never find the macOS llama-server),
// and every walk skips unpacks still being written, the old release's tree an
// update set aside (<archive>.unpacked.svalbard-old), and directories it
// cannot read.
func findMatchingBinary(dir, name string) (string, error) {
	var direct, nested string
	walkingBin := filepath.Base(dir) == "bin"
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if path != dir && d != nil && d.IsDir() {
				return filepath.SkipDir // one unreadable tree hides no other tool
			}
			return err
		}
		if d.IsDir() && filepath.Dir(path) == dir && ((walkingBin && platformDirs[d.Name()]) || isPartialDir(d.Name()) || strings.Contains(d.Name(), UnpackedSuffix+".")) {
			return filepath.SkipDir // the last also skips an update's set-aside tree
		}
		if d.IsDir() || d.Name() != name || !isExecutable(path) {
			return nil
		}
		if filepath.Dir(path) == dir {
			direct = path
			return nil
		}
		nested = path
		return io.EOF
	})
	if err != nil && err != io.EOF {
		return "", err
	}
	found := nested
	if found == "" {
		found = direct
	}
	if found == "" {
		return "", fmt.Errorf("%s not found in %s", name, dir)
	}
	return found, nil
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode()&0o111 != 0
}
