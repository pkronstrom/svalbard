package commands

import (
	"fmt"
	"io"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
)

// LoadCatalog loads the catalog and prints one warning to w for each user
// recipe and user preset it skipped.
func LoadCatalog(w io.Writer) (*catalog.Catalog, error) {
	cat, err := catalog.LoadCatalog()
	if err != nil {
		return nil, fmt.Errorf("loading catalog: %w", err)
	}
	for _, skipped := range cat.SkippedUserRecipes() {
		fmt.Fprintf(w, "warning: %s\n", skipped)
	}
	for _, skipped := range cat.SkippedUserPresets() {
		fmt.Fprintf(w, "warning: %s\n", skipped)
	}
	return cat, nil
}

// LoadVaultCatalog is LoadCatalog for a command that works on a vault. A
// user recipe the vault holds but this computer does not define is loaded
// from the copy the vault keeps of it, and w is told so.
func LoadVaultCatalog(w io.Writer, vaultRoot string) (*catalog.Catalog, error) {
	cat, err := LoadCatalog(w)
	if err != nil {
		return nil, err
	}
	for _, id := range cat.LoadVaultRecipes(catalog.VaultRecipeDir(vaultRoot)) {
		fmt.Fprintf(w, "note: %s is not defined on this computer; using the vault's copy of its recipe\n", id)
	}
	return cat, nil
}
