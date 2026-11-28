package configurator

import (
	"context"
	"os"
	"path/filepath"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host-cli/internal/toolkit"
)

// cachedPreview returns the path of recipe's thumbnail, fetching and
// normalizing it into the user's cache the first time.
func cachedPreview(ctx context.Context, recipe catalog.Item) (string, error) {
	if recipe.Preview == nil || recipe.Preview.Image == nil || recipe.Preview.Image.URL == "" {
		return "", errNoPreview
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "svalbard", "previews")
	name, err := toolkit.FetchPreview(ctx, dir, recipe.Preview.Image.URL)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}
