package downloader

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// CacheEnvVar is the environment variable holding colon-separated directories
// to search (recursively) for already-downloaded files before fetching them.
const CacheEnvVar = "SVALBARD_CACHE_DIRS"

// CacheDirs returns the configured local cache directories, expanding a leading
// "~/". Returns nil when SVALBARD_CACHE_DIRS is unset or empty.
func CacheDirs() []string {
	raw := os.Getenv(CacheEnvVar)
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var dirs []string
	for _, p := range strings.Split(raw, ":") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if p == "~" || strings.HasPrefix(p, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, strings.TrimPrefix(p[1:], "/"))
			}
		}
		dirs = append(dirs, p)
	}
	return dirs
}

// FindInCache searches dirs recursively for a non-empty file whose path ends
// in filename, returning the first match. filename is a base name, or a
// slash-separated tail such as bin/macos-arm64/jq for a file a vault keeps
// under another name than its download's.
func FindInCache(dirs []string, filename string) (string, bool) {
	tail := string(filepath.Separator) + filepath.FromSlash(filename)
	base := filepath.Base(filepath.FromSlash(filename))
	for _, dir := range dirs {
		var found string
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil // unreadable entry — skip, keep walking
			}
			if !d.IsDir() && d.Name() == base && strings.HasSuffix(path, tail) {
				if info, statErr := d.Info(); statErr == nil && info.Size() > 0 {
					found = path
					return filepath.SkipAll
				}
			}
			return nil
		})
		if found != "" {
			return found, true
		}
	}
	return "", false
}

// ReuseFromCacheWithSHA256 copies a cached file into place when it is what
// url would serve: it accepts the file if the remote Content-Length matches the
// cached size, or if the remote size can't be determined (offline). It returns
// used=false (without error) when the cached file is unsuitable so the caller
// falls back to a normal download. A non-empty expectedSHA256 is checked before
// the copy is promoted.
func ReuseFromCacheWithSHA256(ctx context.Context, cachedPath, url, destPath, expectedSHA256 string, onProgress ...ProgressFunc) (Result, bool, error) {
	info, err := os.Stat(cachedPath)
	if err != nil || info.Size() == 0 {
		return Result{}, false, nil
	}
	if remote, ok := remoteSize(ctx, url); ok && remote != info.Size() {
		return Result{}, false, nil // different version/quant — download instead
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return Result{}, false, fmt.Errorf("create parent dirs: %w", err)
	}
	var progress ProgressFunc
	if len(onProgress) > 0 {
		progress = onProgress[0]
	}
	partial := destPath + ".cache.part"
	if err := copyFile(ctx, cachedPath, partial, info.Size(), progress); err != nil {
		return Result{}, false, fmt.Errorf("copy from cache: %w", err)
	}
	sha, err := computeSHA256Context(ctx, partial)
	if err != nil {
		return Result{}, false, fmt.Errorf("hash cached copy: %w", err)
	}
	if expectedSHA256 != "" && sha != expectedSHA256 {
		_ = os.Remove(partial)
		return Result{}, false, nil
	}
	state := transferState{Version: sidecarVersion, URL: url, ExpectedSHA256: expectedSHA256, Size: info.Size(), SHA256: sha, Complete: true}
	result, err := promote(partial, destPath, destPath+".download.json", state, progress)
	if err != nil {
		return Result{}, false, fmt.Errorf("promote cached copy: %w", err)
	}
	_ = os.Remove(destPath + ".part")
	result.Cached = true
	return result, true, nil
}

// remoteSize reports the URL's content length via a HEAD request. ok is false
// when the size can't be determined (network error, or no Content-Length).
func remoteSize(ctx context.Context, url string) (int64, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength <= 0 {
		return 0, false
	}
	return resp.ContentLength, true
}

func copyFile(ctx context.Context, src, dst string, total int64, progress ProgressFunc) error {
	// A cache on the same APFS volume as the vault (a models folder beside a
	// test vault) is cloned: no second copy of a multi-gigabyte file.
	_ = os.Remove(dst)
	if err := cloneFile(src, dst); err == nil {
		if progress != nil {
			progress(total, total)
		}
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	if err := streamToFile(ctx, out, in, 0, total, progress); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
