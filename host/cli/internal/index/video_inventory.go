package index

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pkronstrom/svalbard/host/cli/internal/zimext"
)

// InventoryVideo is one video in an installed archive, by the source name
// its transcript is indexed under.
type InventoryVideo struct {
	Source string `json:"source"`
	Title  string `json:"title"`
}

type inventoryEntry struct {
	Size    int64            `json:"size"`
	ModTime int64            `json:"mtime_ns"`
	Videos  []InventoryVideo `json:"videos"`
}

// inventoryPath is where listed archives are remembered; tests replace it.
var inventoryPath = func() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "svalbard", "video-inventory.json")
}

// VideoInventory lists the videos in the vault's installed archives, keyed
// by ZIM filename. Archives without video are left out. Listing a video
// archive reads its whole directory, so each listing is remembered on the
// host by the archive's size and modification time.
func VideoInventory(ctx context.Context, root string) (map[string][]InventoryVideo, error) {
	files, err := ScanZIMFiles(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	cache := map[string]inventoryEntry{}
	path := inventoryPath()
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &cache)
		}
	}
	changed := false
	out := map[string][]InventoryVideo{}
	for _, filename := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		full := filepath.Join(root, "zim", filename)
		info, err := os.Stat(full)
		if err != nil {
			return nil, err
		}
		key := filename
		if c, ok := cache[key]; ok && c.Size == info.Size() && c.ModTime == info.ModTime().UnixNano() {
			if len(c.Videos) > 0 {
				out[filename] = c.Videos
			}
			continue
		}
		videos, err := listArchiveVideos(ctx, full, filename)
		if err != nil {
			return nil, fmt.Errorf("listing videos in %s: %w", filename, err)
		}
		cache[key] = inventoryEntry{Size: info.Size(), ModTime: info.ModTime().UnixNano(), Videos: videos}
		changed = true
		if len(videos) > 0 {
			out[filename] = videos
		}
	}
	if changed && path != "" {
		if data, err := json.Marshal(cache); err == nil && os.MkdirAll(filepath.Dir(path), 0o755) == nil {
			tmp := path + ".tmp"
			if os.WriteFile(tmp, data, 0o644) == nil {
				_ = os.Rename(tmp, path)
			}
		}
	}
	return out, nil
}

func listArchiveVideos(ctx context.Context, path, filename string) ([]InventoryVideo, error) {
	archive, err := zimext.OpenArchive(path)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	videos, err := archive.Videos(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]InventoryVideo, 0, len(videos))
	for _, v := range videos {
		out = append(out, InventoryVideo{Source: embeddedSourceName(filename, v.Path), Title: v.Title})
	}
	return out, nil
}
